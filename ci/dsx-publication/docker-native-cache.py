#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Restore verified native image leaves for exact upstream Docker build tags."""

import hashlib
import importlib.util
import json
import os
from pathlib import Path
import re
import subprocess
import sys


_retry_spec = importlib.util.spec_from_file_location("registry_retry", Path(__file__).with_name("registry-retry.py"))
RETRY = importlib.util.module_from_spec(_retry_spec)
_retry_spec.loader.exec_module(RETRY)


STAGING = "127.0.0.1:5000/dsx-build"
DIGEST = re.compile(r"sha256:[0-9a-f]{64}\Z")
TAG = re.compile(r"[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}\Z")
PXE_COMMAND = ('git config --global --add safe.directory /code && git config --global --add safe.directory '
               '/code/pxe/ipxe/upstream && r=0; cargo make --cwd pxe --env PKG_VERSION=${PKG_VERSION} '
               '--env SA_ENABLEMENT=1 build-boot-artifacts-x86-host-sa || r=$?; '
               'chown -R ${HOST_UID}:${HOST_GID} /code 2>/dev/null || true; exit $r')


def confirmed_missing(message):
    """A denied/network/architecture lookup must never become a build request."""
    if RETRY.transient(message) or RETRY.PERMANENT.search(message):
        return False
    if re.search(r"unauthorized|authentication required|access denied|requested access.*denied|"
                 r"forbidden|too many requests|timeout|timed out|connection|certificate|no such host",
                 message, re.I):
        return False
    statuses = re.findall(r"(?:HTTP(?:/[0-9.]+)?\s+(?:status(?:\s+code)?[\s:=]*)?|"
                          r"status(?:\s+code)?[\s:=]+|"
                          r"status from (?:HEAD|GET) request to \S+:\s+)([1-5][0-9]{2})\b",
                          message, re.I)
    return all(status == "404" for status in statuses) and bool(
        re.search(r"manifest unknown|no such manifest|manifest_unknown", message, re.I))


def repository_part(reference):
    return reference.split("@", 1)[0] if "@" in reference else reference.rsplit(":", 1)[0]


class Registry:
    def __init__(self, authfile):
        self.authfile = str(Path(authfile).resolve())
        if not Path(self.authfile).is_file():
            raise ValueError("Scoped Docker authentication file is required")

    def _inspect(self, reference, config=False, local=False):
        args = ["skopeo", "inspect", "--config" if config else "--raw", "--authfile", self.authfile]
        if local:
            args += ["--tls-verify=false"]
        args += ["docker://" + reference]
        result = RETRY.run(args, capture_output=True, check=False)
        if result.returncode:
            message = result.stderr.decode(errors="replace")
            if 0 < result.returncode < 128 and not config and confirmed_missing(message):
                return None
            raise RuntimeError(f"Cannot inspect {reference}: {message.strip()}")
        return result.stdout

    def pin(self, reference, multi=False, local=False, architecture="amd64"):
        raw = self._inspect(reference, local=local)
        if raw is None:
            return None
        manifest = json.loads(raw)
        digest = "sha256:" + hashlib.sha256(raw).hexdigest()
        if "manifests" in manifest:
            platforms = {item.get("platform", {}).get("architecture")
                         for item in manifest["manifests"]
                         if item.get("platform", {}).get("os") == "linux"}
            if multi and not {"amd64", "arm64"}.issubset(platforms):
                raise RuntimeError(f"Final NICo image lacks both required platforms: {reference}")
            candidates = [item for item in manifest["manifests"]
                          if item.get("platform", {}).get("os") == "linux"
                          and item.get("platform", {}).get("architecture") == architecture]
            if len(candidates) != 1:
                raise RuntimeError(f"Image must contain exactly one linux/{architecture} leaf: {reference}")
            digest = candidates[0].get("digest", "")
        elif multi:
            raise RuntimeError(f"Final NICo tag must remain multi-platform: {reference}")
        if not DIGEST.fullmatch(digest):
            raise RuntimeError(f"Invalid registry manifest digest: {reference}")
        pinned = repository_part(reference) + "@" + digest
        config = json.loads(self._inspect(pinned, config=True, local=local))
        if (config.get("os"), config.get("architecture")) != ("linux", architecture):
            raise RuntimeError(f"Image is not linux/{architecture}: {reference}")
        return pinned

    def restore(self, source, destination, architecture="amd64", load=False):
        # Recheck the immutable leaf before copying; malformed metadata cannot
        # replace an ARM build with a source of the wrong architecture.
        if self.pin(source, architecture=architecture) != source:
            raise RuntimeError(f"Native source is not an immutable {architecture} leaf: {source}")
        options = [] if load else ["--preserve-digests", "--dest-tls-verify=false"]
        RETRY.run(["skopeo", "copy", *options, "--override-os", "linux",
                        "--override-arch", architecture, "--src-authfile", self.authfile,
                        "docker://" + source, ("docker-daemon:" if load else "docker://") + destination], check=True)
        if not load and self.pin(destination, local=True, architecture=architecture).split("@", 1)[1] != source.split("@", 1)[1]:
            raise RuntimeError(f"Restored image differs from native source: {destination}")

    def publish_missing(self, source, destination, architecture="amd64"):
        existing = self.pin(destination, architecture=architecture)
        if existing:
            return existing
        expected = self.pin(source, local=True, architecture=architecture)
        if expected is None:
            raise RuntimeError(f"Native build did not produce {source}")
        RETRY.run(["skopeo", "copy", "--preserve-digests", "--override-os", "linux",
                        "--override-arch", architecture, "--src-tls-verify=false",
                        "--dest-authfile", self.authfile, "docker://" + source,
                        "docker://" + destination], check=True)
        verified = self.pin(destination, architecture=architecture)
        if verified is None or verified.split("@", 1)[1] != expected.split("@", 1)[1]:
            raise RuntimeError(f"Published native image failed digest verification: {destination}")
        return verified


def load_metadata(path, publisher=None, workflow=None, repository=None, bundle_tag=None):
    data = json.loads(Path(path).read_text())
    if data.get("version") != 1 or data.get("complete") is not True:
        raise ValueError("Native image metadata is incomplete or unsupported")
    for field, expected in (("publisher_commit", publisher), ("workflow", workflow), ("repository", repository)):
        if expected is not None and data.get(field) != expected:
            raise ValueError(f"Native image metadata has the wrong {field}")
    if bundle_tag is not None and data.get("bundle_tag", "") != bundle_tag:
        raise ValueError("Native image metadata has the wrong bundle_tag")
    repo = data.get("repository", "")
    if not re.fullmatch(r"nvcr\.io/[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+", repo):
        raise ValueError("Native metadata must identify an NGC organization/team repository")
    if not isinstance(data.get("images"), list):
        raise ValueError("Native image mappings are missing")
    mappings = {}
    for item in data["images"]:
        local, source = item.get("local_tag", ""), item.get("source", "")
        image, separator, tag = local.removeprefix(STAGING + "/").partition(":")
        runner = image == "machine-validation-runner" and local == image + ":" + tag
        leaf = (local.startswith(STAGING + "/") and
                (image in {"nico", "nico-buildcontainer", "nico-runtime-container", "machine-validation"}
                 and tag.endswith("-amd64") or image == "boot-artifacts-x86_64" and tag.endswith(("-amd64", "-arm64"))))
        if not (runner or leaf) or not separator or not TAG.fullmatch(tag):
            raise ValueError("Native metadata has an unexpected local image tag")
        suffix = source.removeprefix(repo + "/")
        remote, marker, digest = suffix.partition("@")
        if (not source.startswith(repo + "/") or not re.fullmatch(r"[a-z0-9][a-z0-9_.-]*", remote)
                or not marker or not DIGEST.fullmatch(digest) or item.get("platform") != "linux/" + image_architecture(local)):
            raise ValueError("Native metadata has an invalid registry source or platform")
        if not re.fullmatch(r"[0-9a-f]{40}", item.get("source_revision", "")):
            raise ValueError("Native metadata has no immutable source revision")
        if local in mappings and mappings[local] != source:
            raise ValueError("Native metadata maps one local tag to different sources")
        mappings[local] = source
    return data, mappings


def build_selection(args):
    """Recognize single-output native builds and ARM boot-image packaging."""
    if args[:2] != ["buildx", "build"]:
        return None
    if sum(value in ("--push", "--load") for value in args) != 1 or any(value in ("--output", "-o", "--call", "--target") or
                                   value.startswith(("--output=", "--call=", "--target=")) for value in args):
        return None
    tags, platforms = [], []
    index = 2
    while index < len(args):
        value = args[index]
        if value in ("-t", "--tag", "--platform"):
            index += 1
            if index == len(args):
                return None
            (platforms if value == "--platform" else tags).append(args[index])
        elif value.startswith("--tag="):
            tags.append(value[len("--tag="):])
        elif value.startswith("--platform="):
            platforms.append(value[len("--platform="):])
        elif value.startswith("-t") and value != "-t":
            # Conservatively forward short-option combinations.
            return None
        index += 1
    if len(tags) != 1 or len(platforms) != 1:
        return None
    tag = tags[0]
    if "--load" in args:
        return tag if tag.startswith("machine-validation-runner:") and platforms == ["linux/amd64"] else None
    if platforms == ["linux/amd64"] or (tag.startswith(STAGING + "/boot-artifacts-x86_64:")
                                        and tag.endswith("-arm64") and platforms == ["linux/arm64"]):
        return tag
    return None


def image_architecture(local):
    return "arm64" if local.startswith(STAGING + "/boot-artifacts-x86_64:") and local.endswith("-arm64") else "amd64"


def pxe_selection(args):
    """Match the pinned source cargo wrapper, not arbitrary privileged containers."""
    root = os.environ.get("DANTE_NICO_PXE_SOURCE", "")
    builder = os.environ.get("DANTE_NICO_PXE_BUILDER", "")
    prefix = STAGING + "/nico-pxe-builder:"
    if not root or not builder.startswith(prefix) or not TAG.fullmatch(builder[len(prefix):]):
        return None
    expected = ["run", "--rm", "--privileged", "--volume", root + ":/code",
                "--volume", root + "/target/dante-pxe/cargo:/cargo",
                "--volume", root + "/target/dante-pxe/sccache:/sccache", "--workdir", "/code",
                "--env", "CARGO_HOME=/cargo", "--env", "SCCACHE_DIR=/sccache", "--env", "SA_ENABLEMENT=1"]
    if args[:len(expected)] != expected:
        return None
    tail = args[len(expected):]
    # The shared-cache wrapper adds only these two dependency mounts. Preserve
    # the exact command/source contract before accepting the native boot cache.
    shared = os.environ.get("DANTE_CARGO_CACHE_ROOT", "")
    if shared and len(tail) == 16:
        mounts = ["--volume", shared + "/registry:/cargo/registry",
                  "--volume", shared + "/git:/cargo/git"]
        if tail[8:12] != mounts:
            return None
        tail = tail[:8] + tail[12:]
    if len(tail) != 12 or tail[8:] != [builder, "sh", "-c", PXE_COMMAND]:
        return None
    for index, name in enumerate(("PKG_VERSION", "VERSION", "HOST_UID", "HOST_GID")):
        if tail[index * 2] != "--env" or not tail[index * 2 + 1].startswith(name + "="):
            return None
    return STAGING + "/boot-artifacts-x86_64:" + builder[len(prefix):]


def restore_boot(args):
    selected = pxe_selection(args)
    if selected is None:
        return False
    data, mappings = load_metadata(os.environ["DSX_NATIVE_IMAGES"], bundle_tag=os.environ.get("DSX_BUNDLE_TAG", ""))
    tags = [selected + "-" + arch for arch in ("amd64", "arm64")]
    if not any(tag in mappings for tag in tags):
        return False
    if not all(tag in mappings for tag in tags):
        raise ValueError("Native x86 boot artifacts require both packaging platforms")
    revision = subprocess.check_output(["git", "-C", os.environ["DANTE_NICO_PXE_SOURCE"], "rev-parse", "HEAD"], text=True).strip()
    if any(item["source_revision"] != revision for item in data["images"] if item["local_tag"] in tags):
        raise ValueError("Native x86 boot artifacts do not match the source checkout")
    registry = Registry(os.environ["DSX_NATIVE_AUTHFILE"])
    for tag in tags:
        registry.restore(mappings[tag], tag, architecture=image_architecture(tag))
    print(f"Using verified native x86 boot artifacts {selected}", flush=True)
    return True


def main(args):
    if args[:1] == ["--validate"]:
        if len(args) not in (5, 6):
            raise ValueError("Usage: --validate METADATA PUBLISHER_SHA WORKFLOW REPOSITORY [BUNDLE_TAG]")
        load_metadata(*args[1:5], args[5] if len(args) == 6 else os.environ.get("DSX_BUNDLE_TAG", ""))
        return 0
    real = os.environ["DSX_REAL_DOCKER"]
    if restore_boot(args):
        return 0
    selected = build_selection(args)
    if selected is not None:
        _, mappings = load_metadata(os.environ["DSX_NATIVE_IMAGES"], bundle_tag=os.environ.get("DSX_BUNDLE_TAG", ""))
        if selected in mappings:
            registry = Registry(os.environ["DSX_NATIVE_AUTHFILE"])
            if selected.startswith("machine-validation-runner:"):
                registry.restore(mappings[selected], selected, load=True)
            elif image_architecture(selected) == "arm64":
                registry.restore(mappings[selected], selected, architecture="arm64")
            else:
                registry.restore(mappings[selected], selected)
            print(f"Using verified native {image_architecture(selected)} image {selected}", flush=True)
            return 0
    os.execv(real, [real, *args])


if __name__ == "__main__":
    try:
        sys.exit(main(sys.argv[1:]))
    except (ValueError, RuntimeError, KeyError, OSError, subprocess.CalledProcessError) as error:
        print(f"Native image cache: {error}", file=sys.stderr)
        sys.exit(1)
