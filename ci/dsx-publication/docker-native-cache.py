#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Restore verified native image leaves for exact upstream Docker build tags."""

import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
import sys


STAGING = "127.0.0.1:5000/dsx-build"
DIGEST = re.compile(r"sha256:[0-9a-f]{64}\Z")
TAG = re.compile(r"[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}\Z")


def confirmed_missing(message):
    """A denied/network/architecture lookup must never become a build request."""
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
        result = subprocess.run(args, capture_output=True, check=False)
        if result.returncode:
            message = result.stderr.decode(errors="replace")
            if not config and confirmed_missing(message):
                return None
            raise RuntimeError(f"Cannot inspect {reference}: {message.strip()}")
        return result.stdout

    def pin(self, reference, multi=False, local=False):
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
                          and item.get("platform", {}).get("architecture") == "amd64"]
            if len(candidates) != 1:
                raise RuntimeError(f"Image must contain exactly one linux/amd64 leaf: {reference}")
            digest = candidates[0].get("digest", "")
        elif multi:
            raise RuntimeError(f"Final NICo tag must remain multi-platform: {reference}")
        if not DIGEST.fullmatch(digest):
            raise RuntimeError(f"Invalid registry manifest digest: {reference}")
        pinned = repository_part(reference) + "@" + digest
        config = json.loads(self._inspect(pinned, config=True, local=local))
        if (config.get("os"), config.get("architecture")) != ("linux", "amd64"):
            raise RuntimeError(f"Image is not linux/amd64: {reference}")
        return pinned

    def restore(self, source, destination):
        # Recheck the immutable leaf before copying; malformed metadata cannot
        # replace an ARM build with a source of the wrong architecture.
        if self.pin(source) != source:
            raise RuntimeError(f"Native source is not an immutable amd64 leaf: {source}")
        subprocess.run(["skopeo", "copy", "--preserve-digests", "--override-os", "linux",
                        "--override-arch", "amd64", "--src-authfile", self.authfile,
                        "--dest-tls-verify=false", "docker://" + source,
                        "docker://" + destination], check=True)
        if self.pin(destination, local=True).split("@", 1)[1] != source.split("@", 1)[1]:
            raise RuntimeError(f"Restored image differs from native source: {destination}")

    def publish_missing(self, source, destination):
        existing = self.pin(destination)
        if existing:
            return existing
        expected = self.pin(source, local=True)
        if expected is None:
            raise RuntimeError(f"Native build did not produce {source}")
        subprocess.run(["skopeo", "copy", "--preserve-digests", "--override-os", "linux",
                        "--override-arch", "amd64", "--src-tls-verify=false",
                        "--dest-authfile", self.authfile, "docker://" + source,
                        "docker://" + destination], check=True)
        verified = self.pin(destination)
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
        if (not local.startswith(STAGING + "/") or image not in
                {"nico", "nico-buildcontainer", "nico-runtime-container"} or
                not separator or not TAG.fullmatch(tag) or not tag.endswith("-amd64")):
            raise ValueError("Native metadata has an unexpected local image tag")
        suffix = source.removeprefix(repo + "/")
        remote, marker, digest = suffix.partition("@")
        if (not source.startswith(repo + "/") or not re.fullmatch(r"[a-z0-9][a-z0-9_.-]*", remote)
                or not marker or not DIGEST.fullmatch(digest) or item.get("platform") != "linux/amd64"):
            raise ValueError("Native metadata has an invalid registry source or platform")
        if local in mappings and mappings[local] != source:
            raise ValueError("Native metadata maps one local tag to different sources")
        mappings[local] = source
    return data, mappings


def build_selection(args):
    """Recognize only an ordinary, single-output AMD64 build command."""
    if args[:2] != ["buildx", "build"]:
        return None
    if "--push" not in args or any(value in ("--load", "--output", "-o", "--call", "--target") or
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
    return tags[0] if len(tags) == 1 and platforms == ["linux/amd64"] else None


def main(args):
    if args[:1] == ["--validate"]:
        if len(args) not in (5, 6):
            raise ValueError("Usage: --validate METADATA PUBLISHER_SHA WORKFLOW REPOSITORY [BUNDLE_TAG]")
        load_metadata(*args[1:5], args[5] if len(args) == 6 else os.environ.get("DSX_BUNDLE_TAG", ""))
        return 0
    real = os.environ["DSX_REAL_DOCKER"]
    selected = build_selection(args)
    if selected is not None:
        _, mappings = load_metadata(os.environ["DSX_NATIVE_IMAGES"], bundle_tag=os.environ.get("DSX_BUNDLE_TAG", ""))
        if selected in mappings:
            Registry(os.environ["DSX_NATIVE_AUTHFILE"]).restore(mappings[selected], selected)
            print(f"Using verified native amd64 image {selected}", flush=True)
            return 0
    os.execv(real, [real, *args])


if __name__ == "__main__":
    try:
        sys.exit(main(sys.argv[1:]))
    except (ValueError, RuntimeError, KeyError, OSError, subprocess.CalledProcessError) as error:
        print(f"Native image cache: {error}", file=sys.stderr)
        sys.exit(1)
