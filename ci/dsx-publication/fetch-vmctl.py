#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Fetch and verify a bundle's Linux vmctl executables without executing them."""

import argparse
import gzip
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import re
import struct
import subprocess
import tarfile
import tempfile


SPEC = importlib.util.spec_from_file_location("bundle", Path(__file__).with_name("bundle.py"))
BUNDLE = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(BUNDLE)
MAX_ARCHIVE = 8 << 30
MAX_JSON = 65536
OCI = "application/vnd.oci.image."
HEX = re.compile(r"[0-9a-f]{64}\Z")
NAMES = {"vm", "vm-library"}


class Registry(BUNDLE.Registry):
    def download(self, operation, reference, output):
        subprocess.run(["oras", operation, "fetch", "--registry-config", self.authfile,
                        "--output", str(output), reference], capture_output=True, check=True)

    def manifest(self, reference):
        with tempfile.TemporaryDirectory(prefix="dante-vmctl-manifest-") as directory:
            path = Path(directory) / "manifest.json"
            self.download("manifest", reference, path)
            if path.stat().st_size > MAX_JSON:
                raise ValueError("Artifact manifest exceeds size limit")
            raw = path.read_bytes()
            if "sha256:" + hashlib.sha256(raw).hexdigest() != reference.rpartition("@")[2]:
                raise ValueError("Artifact manifest digest mismatch")
            return json.loads(raw)

    def blob(self, reference, output):
        self.download("blob", reference, output)


def check_source(source, commit):
    if not re.fullmatch(r"[0-9a-f]{40}", commit):
        raise ValueError("Bundle requires an immutable publisher commit")
    head = subprocess.check_output(["git", "-C", str(source), "rev-parse", "HEAD"], text=True).strip()
    dirty = subprocess.check_output(["git", "-C", str(source), "status", "--porcelain",
                                     "--untracked-files=normal"], text=True)
    if head != commit or dirty:
        raise ValueError("Use a clean source checkout matching the bundle publisher commit")


def select(manifest, architecture):
    if (architecture not in ("amd64", "arm64") or manifest.get("schema_version") != 1
            or manifest.get("complete") is not True or
            any(not manifest.get(field) for field in ("images", "charts", "vmctl"))):
        raise ValueError("Use a complete verified bundle and a Linux target architecture")
    repository, tag = manifest["repository"], manifest["tag"]
    BUNDLE.VMCTL.validate(repository, tag)
    choices = [item for item in manifest["vmctl"]
               if item.get("kind") == "cli" and item.get("platform") == "linux/" + architecture]
    if len(choices) != 1:
        raise ValueError("Bundle must contain exactly one matching vmctl CLI artifact")
    entry = choices[0]
    key = BUNDLE.VMCTL.key_hex(entry.get("input_key", ""))
    expected = repository + "/vmctl-cli:" + BUNDLE.VMCTL.TAGS.image_tag("inputs-" + key, tag)
    if entry.get("reference") != expected or not BUNDLE.DIGEST.fullmatch(entry.get("digest", "")):
        raise ValueError("CLI reference or digest does not match its bundle input identity")
    executables = entry.get("executables", [])
    if (len(executables) != 2 or {item.get("path") for item in executables} != {"bin/" + name for name in NAMES}
            or any(item.get("architecture") != architecture or not HEX.fullmatch(item.get("sha256", ""))
                   for item in executables)):
        raise ValueError("CLI must describe both verified target executables")
    return entry


def descriptor(value, media_type, limit):
    if (not isinstance(value, dict) or value.get("mediaType") != media_type or value.get("urls")
            or type(value.get("size")) is not int or not 0 < value["size"] <= limit
            or not BUNDLE.DIGEST.fullmatch(value.get("digest", ""))):
        raise ValueError("Artifact descriptor has an unsupported format")
    return value


def get_blob(registry, repository, item, output):
    registry.blob(repository + "@" + item["digest"], output)
    if (output.is_symlink() or not output.is_file() or output.stat().st_size != item["size"]
            or "sha256:" + BUNDLE.VMCTL.file_digest(output) != item["digest"]):
        raise ValueError("Artifact blob digest or size mismatch")


def unpack(layer, archive, stage, entry, config, architecture):
    digest, size = hashlib.sha256(), 0
    with gzip.open(layer, "rb") as compressed, archive.open("xb") as raw:
        while chunk := compressed.read(1024 * 1024):
            size += len(chunk)
            if size > MAX_ARCHIVE:
                raise ValueError("Artifact archive exceeds size limit")
            digest.update(chunk)
            raw.write(chunk)
    if digest.hexdigest() != config["config"]["Labels"]["io.vm.archive.sha256"]:
        raise ValueError("Uncompressed artifact archive digest mismatch")
    expected = {Path(item["path"]).name: item for item in entry["executables"]}
    seen = set()
    with tarfile.open(archive, "r:") as stream:
        for member in stream:
            if (member.name not in NAMES or member.name in seen or not member.isreg()
                    or member.linkname or member.sparse is not None or not 0 < member.size <= MAX_ARCHIVE):
                raise ValueError("Artifact archive has an unexpected, duplicate or unsafe entry")
            seen.add(member.name)
            output = stage / member.name
            digest = hashlib.sha256()
            with stream.extractfile(member) as source, output.open("xb") as target:
                while chunk := source.read(1024 * 1024):
                    digest.update(chunk)
                    target.write(chunk)
            with output.open("rb") as binary:
                header = binary.read(64)
            if (digest.hexdigest() != expected[member.name]["sha256"] or len(header) < 64
                    or header[:7] != b"\x7fELF\x02\x01\x01" or header[7] not in (0, 3)
                    or struct.unpack_from("<H", header, 18)[0] != {"amd64": 62, "arm64": 183}[architecture]):
                raise ValueError("CLI executable digest or ELF architecture mismatch")
            output.chmod(0o755)
        # Tar readers stop at a zero header. Reject another hidden archive after it.
        with archive.open("rb") as remainder:
            remainder.seek(stream.offset)
            while chunk := remainder.read(1024 * 1024):
                if any(chunk):
                    raise ValueError("Artifact archive contains trailing entries")
    if seen != NAMES:
        raise ValueError("Artifact archive is missing a CLI executable")


def fetch(bundle, architecture, output, source, authfile, registry=None):
    manifest = json.loads(Path(bundle).read_text())
    entry = select(manifest, architecture)
    source, output = Path(source).resolve(), Path(output).absolute()
    if os.path.lexists(output) or output.resolve().is_relative_to(source):
        raise ValueError("Output must be a new directory outside the clean source checkout")
    output = output.resolve()
    check_source(source, manifest.get("publisher_commit", ""))
    registry = registry or Registry(authfile)
    BUNDLE.verify_reference(registry, manifest["repository"], entry)
    repository = entry["reference"].rsplit(":", 1)[0]
    image = registry.manifest(repository + "@" + entry["digest"])
    if image.get("schemaVersion") != 2 or image.get("mediaType") != OCI + "manifest.v1+json" or len(image.get("layers", [])) != 1:
        raise ValueError("CLI artifact has an unsupported OCI manifest")
    cfg = descriptor(image.get("config"), OCI + "config.v1+json", MAX_JSON)
    layer = descriptor(image["layers"][0], OCI + "layer.v1.tar+gzip", MAX_ARCHIVE)
    output.parent.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(prefix=".dante-vmctl-", dir=output.parent) as temporary:
        temporary = Path(temporary)
        config_path, layer_path = temporary / "config.json", temporary / "layer.gz"
        get_blob(registry, repository, cfg, config_path)
        config = json.loads(config_path.read_text())
        labels = config.get("config", {}).get("Labels", {})
        archive_hash = labels.get("io.vm.archive.sha256", "")
        if (config.get("os") != "linux" or config.get("architecture") != architecture
                or labels.get("io.vm.artifact.schema") != "vm.directory/registry/v1"
                or labels.get("io.vm.artifact.kind") != "cli"
                or labels.get("io.vm.artifact.inputs") != BUNDLE.VMCTL.key_hex(entry["input_key"])
                or not HEX.fullmatch(archive_hash) or config.get("rootfs") != {"type": "layers", "diff_ids": ["sha256:" + archive_hash]}):
            raise ValueError("CLI artifact schema, build inputs, platform or layer identity mismatch")
        get_blob(registry, repository, layer, layer_path)
        stage = temporary / "output"
        stage.mkdir(mode=0o755)
        unpack(layer_path, temporary / "archive.tar", stage, entry, config, architecture)
        receipt = {"schema_version": 1, **{key: manifest[key] for key in ("repository", "tag", "publisher_commit")},
                   **{key: entry[key] for key in ("platform", "reference", "digest", "input_key", "executables")}}
        (stage / "selection.json").write_text(json.dumps(receipt, indent=2) + "\n")
        if os.path.lexists(output):
            raise ValueError("Output appeared during download; refusing to replace it")
        os.rename(stage, output)
    return {**receipt, "local_vm_binary_path": str(output / "vm"),
            "vm_binary_sha256": next(item["sha256"] for item in entry["executables"] if item["path"] == "bin/vm")}


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("bundle")
    parser.add_argument("--architecture", choices=("amd64", "arm64"), required=True, help="Verified target Linux host architecture")
    parser.add_argument("--output", required=True)
    parser.add_argument("--source", required=True, help="Clean matching publisher source checkout")
    parser.add_argument("--authfile", default=str(Path(os.environ.get("DOCKER_CONFIG", str(Path.home() / ".docker"))) / "config.json"))
    print(json.dumps(fetch(**vars(parser.parse_args())), indent=2))
