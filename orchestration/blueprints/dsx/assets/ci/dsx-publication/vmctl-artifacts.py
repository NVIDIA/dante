#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Publish immutable bundle aliases for the vmctl artifact catalog."""
import argparse
from concurrent.futures import ThreadPoolExecutor
import gzip
import hashlib
import shutil
import tarfile
import tempfile
import importlib.util
import json
from pathlib import Path
import re
import subprocess
import struct

HEX = re.compile(r"[0-9a-f]{64}\Z")
DIGEST = re.compile(r"sha256:[0-9a-f]{64}\Z")

# Reuse the existing conservative distinction between missing and denied tags.
_spec = importlib.util.spec_from_file_location("native_cache", Path(__file__).with_name("docker-native-cache.py"))
_cache = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(_cache)
RETRY = _cache.RETRY
_tag_spec = importlib.util.spec_from_file_location("bundle_tags", Path(__file__).with_name("bundle-tags.py"))
TAGS = importlib.util.module_from_spec(_tag_spec)
_tag_spec.loader.exec_module(TAGS)


def validate(repository, tag):
    if not re.fullmatch(r"nvcr\.io/[a-z0-9]+(?:[._-]+[a-z0-9]+)*(?:/[a-z0-9]+(?:[._-]+[a-z0-9]+)*)?", repository):
        raise ValueError("Select an NGC organization or organization/team repository")
    TAGS.validate_tag(tag)


def key_hex(value):
    key = value.removeprefix("sha256:")
    if not HEX.fullmatch(key):
        raise ValueError("vmctl artifact requires a SHA-256 input key")
    return key


def file_digest(path):
    digest = hashlib.sha256()
    with path.open("rb") as source:
        while chunk := source.read(1024 * 1024):
            digest.update(chunk)
    return digest.hexdigest()


def device_catalog(root):
    source = root / "source"
    catalog = {"mlx5": "devices/mlx5/cmd/mlx5-device", "power_reset_controller": "devices/power_reset_controller"}
    for name, package in catalog.items():
        if not (source / package / "main.go").is_file():
            raise ValueError("Required native device source is missing: " + name)
    for name, package in (("mlx5-direct", "devices/mlx5/cmd/mlx5-direct"),
                          ("mlx5-uefi", "devices/mlx5/cmd/mlx5-device-uefi")):
        if (source / package / "main.go").is_file():
            catalog[name] = package
    return catalog


def firmware_inventory(root, catalog):
    path = root / "reports/firmware.json"
    firmware = json.loads(path.read_text()) if path.is_file() else []
    expected = {"mlx5-arm64-option-rom"} if {"mlx5-direct", "mlx5-uefi"}.intersection(catalog) else set()
    if {entry.get("name") for entry in firmware} != expected or len(firmware) != len(expected):
        raise ValueError("The complete source-supported option-ROM catalog is required")
    for entry in firmware:
        directory = root / "firmware" / entry["name"]
        rom = directory / "15b3a2dc.efirom"
        source = directory / "SOURCE.json"
        license_file = directory / "COPYING.ipxe"
        if any(path.is_symlink() or not path.is_file() for path in (rom, source, license_file)):
            raise ValueError("Option-ROM package is missing firmware, license or source provenance")
        provenance = json.loads(source.read_text())
        digest = file_digest(rom)
        if (entry.get("platform") != "uefi/arm64" or entry.get("sha256") != digest
                or entry.get("provenance") != provenance or provenance.get("rom_sha256") != digest
                or provenance.get("target") != "bin-arm64-efi/15b3a2dc.efirom"):
            raise ValueError("Option-ROM package differs from its verified build report")
        key_hex(entry.get("input_key", ""))
    return firmware


def verify_build(root, repository, architecture):
    if architecture not in ("amd64", "arm64"):
        raise ValueError("A native Linux build architecture is required")
    outputs = []
    for path in sorted((root / "bin").rglob("*")):
        if not path.is_file():
            continue
        target = path.parent.name.removeprefix("linux-") if path.parent.name.startswith("linux-") else architecture
        expected = {"amd64": 62, "arm64": 183}[target]
        with path.open("rb") as stream:
            header = stream.read(20)
        if path.is_symlink() or len(header) < 20 or header[:6] != b"\x7fELF\x02\x01" or struct.unpack_from("<H", header, 18)[0] != expected:
            raise ValueError("Unexpected executable architecture: " + str(path))
        outputs.append({"path": str(path.relative_to(root)), "architecture": target, "sha256": file_digest(path)})
    catalog = device_catalog(root)
    digests = {(root / f"reports/{name}.digest").read_text().strip() for name in catalog}
    devices = [entry for entry in json.loads((root / "reports/devices.json").read_text()) if entry["digest"] in digests]
    if len(devices) != len(catalog) or {entry["metadata"]["name"] for entry in devices} != set(catalog):
        raise ValueError("All source-supported native device packages must be built")
    for entry in devices:
        metadata = entry["metadata"]
        key_hex(entry["digest"])
        if metadata["platform"]["architecture"] != architecture:
            raise ValueError("Native device architecture does not match its build host")
        library = root / "state/device-packages" / key_hex(entry["digest"]) / "device.so"
        with library.open("rb") as stream:
            header = stream.read(20)
        if (library.is_symlink() or "sha256:" + file_digest(library) != metadata["library"]["digest"]
                or len(header) < 20 or header[:6] != b"\x7fELF\x02\x01"
                or struct.unpack_from("<H", header, 18)[0] != {"amd64": 62, "arm64": 183}[architecture]):
            raise ValueError("Native device digest or architecture is invalid")
    firmware_inventory(root, catalog)
    report = {"registry": repository, "publication_enabled": True, "host_architecture": architecture,
              "devices": devices, "executables": outputs}
    (root / "reports/build.json").write_text(json.dumps(report, indent=2) + "\n")


def inventory(root, repository, tag):
    validate(repository, tag)
    build = json.loads((root / "reports/build.json").read_text())
    if build.get("registry") != repository or build.get("publication_enabled") is not True:
        raise ValueError("vmctl build report does not confirm publication to this registry")
    host_arch = build.get("host_architecture")
    if host_arch not in ("amd64", "arm64"):
        raise ValueError("vmctl build report requires a native host architecture")
    result = []

    def add(kind, key, **fields):
        name = f"{repository}/vmctl-{kind}"
        original_tag = "inputs-" + key_hex(key)
        canonical = name + ":" + original_tag
        result.append({"kind": kind, "input_key": "sha256:" + key_hex(key),
                       "canonical_reference": canonical,
                       "reference": name + ":" + TAGS.image_tag(original_tag, tag), **fields})

    catalog = device_catalog(root)
    devices = build.get("devices", [])
    if len(devices) != len(catalog):
        raise ValueError("All source-supported native device packages are required")
    names = set()
    for device in devices:
        metadata = device["metadata"]
        if metadata["platform"]["architecture"] != host_arch or not DIGEST.fullmatch(device["digest"]):
            raise ValueError("Native device package metadata is invalid")
        names.add(metadata["name"])
        add("devices", metadata.get("build_input_hash", device["digest"]), name=metadata["name"],
            platform="linux/" + host_arch, expected_digest=device["digest"])
    if names != set(catalog):
        raise ValueError("Native device packages must match the source-supported catalog")

    for firmware in firmware_inventory(root, catalog):
        fields = dict(firmware)
        key = fields.pop("input_key")
        add("firmware", key, **fields)

    outputs = {}
    cli = None
    cli_outputs = []
    for executable in build.get("executables", []):
        path = executable["path"]
        if path in ("bin/vm", "bin/vm-library"):
            cli_outputs.append(executable)
            if path == "bin/vm":
                cli = executable
        elif re.fullmatch(r"bin/linux-(arm64|amd64)/[a-z0-9-]+", path):
            outputs.setdefault(executable["sha256"], []).append(executable)
        else:
            raise ValueError("Unexpected executable in vmctl build report")
        local = root / path
        if local.is_symlink() or file_digest(local) != executable["sha256"]:
            raise ValueError("Executable does not match the verified build report")
    if (cli is None or cli["architecture"] != host_arch
            or {entry["path"] for entry in cli_outputs} != {"bin/vm", "bin/vm-library"}
            or any(entry["architecture"] != host_arch for entry in cli_outputs)):
        raise ValueError("Verified host-native vmctl executable is required")
    if {item["architecture"] for entries in outputs.values() for item in entries} != {"arm64", "amd64"}:
        raise ValueError("Both ARM64 and AMD64 helpers are required")
    matched = set()
    for directory in sorted((root / "state/dante-helper-cache").iterdir()):
        if directory.is_symlink() or not directory.is_dir():
            raise ValueError("Unexpected helper cache entry")
        # The cache directory uses the full SHA-256 key, including its prefix.
        key = key_hex(directory.name)
        binary = directory / "binary"
        checksum = directory / "content.sha256"
        if binary.is_symlink() or checksum.is_symlink():
            raise ValueError("Helper cache files must not be symlinks")
        digest = file_digest(binary)
        if checksum.read_text().strip() != digest or digest not in outputs:
            raise ValueError("Helper cache entry does not match a verified executable")
        matched.add(digest)
        add("helpers", key, executables=outputs[digest])
    if matched != set(outputs):
        raise ValueError("Some helpers have no published cache artifact")
    add("cli", (root / "reports/cli-key").read_text().strip(), name="vm", platform="linux/" + host_arch, executable=cli, executables=cli_outputs)
    runtime = json.loads((root / "reports/native-qemu.json").read_text())
    if runtime.get("verified") is not True or runtime.get("platform") != "linux/" + host_arch:
        raise ValueError("Verified host-native QEMU runtime is required")
    runtime.pop("directory", None)
    key = runtime.pop("input_key")
    runtime.pop("kind", None)
    add("native-qemu", key, **runtime)
    if host_arch == "amd64":
        disks = json.loads((root / "reports/blank-disks.json").read_text())
        if {disk["name"] for disk in disks} not in ({"dpf-host-arm64"}, {"legacy-blank-host", "legacy-dpu-target", "dpf-dpu-target", "dpf-host-amd64", "dpf-host-arm64"}):
            raise ValueError("The complete standalone blank-disk catalog is required")
        for disk in disks:
            disk = dict(disk)
            key = disk.pop("input_key")
            add("images", key, **disk)
    canonical = [entry["canonical_reference"] for entry in result]
    if len(set(canonical)) != len(canonical):
        raise ValueError("Duplicate vmctl artifact reference")
    return result


class Registry:
    def __init__(self, authfile):
        self.authfile = str(authfile)

    def resolve(self, reference):
        # Fetch and hash the actual bytes, avoiding mutable-tag races between a
        # descriptor lookup and the subsequent copy. OCI custom artifact types
        # are supported by ORAS, including native-device package configs.
        result = RETRY.run(["oras", "manifest", "fetch", "--output", "-", "--registry-config", self.authfile,
                                 reference], capture_output=True, check=False)
        if result.returncode:
            message = result.stderr.decode(errors="replace")
            # ORAS normalizes a manifest GET's HTTP 404 to ErrNotFound.
            # Match that exact reference and operation; a generic "not found"
            # could instead be a missing credential helper or another failure.
            missing = f'failed to fetch the content of "{reference}": {reference}: not found'
            missing_messages = {prefix + missing for prefix in ("", "Error: ", "Error response from registry: ")}
            if 0 < result.returncode < 128 and (message.strip() in missing_messages or _cache.confirmed_missing(message)):
                return None
            raise RuntimeError(f"Cannot inspect vmctl artifact {reference}: {message.strip()}")
        if json.loads(result.stdout).get("schemaVersion") != 2:
            raise ValueError("Artifact has an unsupported registry manifest")
        return "sha256:" + hashlib.sha256(result.stdout).hexdigest()

    def alias(self, entry):
        source = entry["canonical_reference"]
        if "@" in source:
            source_repository, source_digest = source.rsplit("@", 1)
            if not DIGEST.fullmatch(source_digest) or ":" in source_repository.rsplit("/", 1)[-1]:
                raise ValueError("Pinned artifact source must use a repository and SHA-256 digest")
        else:
            source_repository, source_digest = source.rsplit(":", 1)[0], None
        digest = self.resolve(source)
        if digest is None:
            raise ValueError(f"Build did not publish {source}")
        if source_digest is not None and source_digest != digest:
            raise ValueError("Pinned artifact manifest digest mismatch")
        if entry.get("expected_digest", digest) != digest:
            raise ValueError("Published device differs from its verified build report")
        destination = entry["reference"]
        existing = self.resolve(destination)
        if existing is not None and existing != digest:
            raise ValueError(f"Bundle artifact tag already contains different content: {destination}")
        pinned = source_repository + "@" + digest
        if existing is None:
            if source_repository == destination.rsplit(":", 1)[0]:
                # The complete manifest/index and all of its blobs already
                # reside here. A new tag needs only a manifest operation.
                RETRY.run(["oras", "tag", "--registry-config", self.authfile,
                           pinned, destination.rsplit(":", 1)[1]], check=True)
            else:
                RETRY.run(["oras", "cp", "--from-registry-config", self.authfile,
                           "--to-registry-config", self.authfile, pinned, destination], check=True)
        if self.resolve(destination) != digest:
            raise ValueError(f"Bundle artifact alias failed digest verification: {destination}")
        return {**entry, "digest": digest, "source": pinned}


def alias_all(registry, entries):
    """Retag independent artifacts with a fixed bound on registry requests."""
    references = [entry["reference"] for entry in entries]
    if len(set(references)) != len(references):
        raise ValueError("Duplicate vmctl bundle alias")
    with ThreadPoolExecutor(max_workers=4) as executor:
        return list(executor.map(registry.alias, entries))


def directory_layout(directory, layout, kind, key, arch):
    """Write a deterministic single-layer OCI image readable by fetch-vmctl."""
    blobs = layout / "blobs/sha256"
    blobs.mkdir(parents=True)
    media = "application/vnd.oci.image."

    def descriptor(path, suffix):
        digest = file_digest(path)
        size = path.stat().st_size
        path.rename(blobs / digest)
        return {"mediaType": media + suffix, "digest": "sha256:" + digest, "size": size}

    def document(value, suffix):
        path = layout / "document"
        path.write_text(json.dumps(value, sort_keys=True, separators=(",", ":")))
        return descriptor(path, suffix)

    raw = layout / "archive.tar"
    with tarfile.open(raw, "w") as archive:
        for path in sorted(directory.rglob("*")):
            if path.is_dir() and not path.is_symlink():
                continue
            if path.is_symlink() and (kind != "native-qemu" or path.readlink().is_absolute()
                                      or not path.resolve(strict=True).is_relative_to(directory)):
                raise ValueError("Unsafe artifact symlink")
            info = archive.gettarinfo(str(path), path.relative_to(directory).as_posix())
            info.uid = info.gid = info.mtime = 0
            info.uname = info.gname = ""
            if info.isreg():
                info.mode = 0o755 if info.mode & 0o111 else 0o644
                with path.open("rb") as stream:
                    archive.addfile(info, stream)
            elif info.issym():
                archive.addfile(info)
            else:
                raise ValueError("Unsupported artifact file")
    diff = file_digest(raw)
    layer = layout / "layer"
    with raw.open("rb") as source, layer.open("wb") as dest, gzip.GzipFile(filename="", fileobj=dest, mode="wb", mtime=0) as out:
        shutil.copyfileobj(source, out)
    labels = {"io.vm.artifact.schema": "vm.directory/registry/v1", "io.vm.artifact.kind": kind,
              "io.vm.artifact.inputs": key_hex(key), "io.vm.archive.sha256": diff}
    config = document({"os": "linux", "architecture": arch, "config": {"Labels": labels},
                       "rootfs": {"type": "layers", "diff_ids": ["sha256:" + diff]}}, "config.v1+json")
    manifest = document({"schemaVersion": 2, "mediaType": media + "manifest.v1+json", "config": config,
                         "layers": [descriptor(layer, "layer.v1.tar+gzip")]}, "manifest.v1+json")
    manifest["annotations"] = {"org.opencontainers.image.ref.name": "artifact"}
    (layout / "oci-layout").write_text('{"imageLayoutVersion":"1.0.0"}')
    (layout / "index.json").write_text(json.dumps({"schemaVersion": 2, "manifests": [manifest]}))
    return manifest["digest"]


def upload(root, repository, tag, registry):
    build = json.loads((root / "reports/build.json").read_text())
    cli = root / "cli"
    cli.mkdir()
    for name in ("vm", "vm-library"):
        shutil.copy2(root / "bin" / name, cli / name)
    identity = {path.name: file_digest(path) for path in cli.iterdir()}
    (root / "reports/cli-key").write_text(hashlib.sha256(json.dumps(identity, sort_keys=True).encode()).hexdigest())
    for entry in inventory(root, repository, tag):
        upload_entry(root, entry, registry, build["host_architecture"])


def upload_entry(root, entry, registry, arch):
    ref, kind = entry["canonical_reference"], entry["kind"]
    existing = registry.resolve(ref)
    if kind in ("devices", "images"):
        if existing is None:
            args = (["devices", "push", entry["expected_digest"]] if kind == "devices"
                    else ["image", "push", entry["image_hash"]])
            subprocess.run([root / "bin/vm", "--state-dir", root / "state", *args, ref],
                           cwd=root / "state", check=True)
        if kind == "devices" and registry.resolve(ref) != entry["expected_digest"]:
            raise ValueError("Unexpected device manifest digest")
        if kind == "images":
            metadata = json.loads(subprocess.run([root / "bin/vm", "--state-dir", root / "state",
                                                  "image", "inspect", "--remote", ref],
                                                 capture_output=True, check=True).stdout)
            if (metadata["vm_hash"] != entry["image_hash"] or metadata["manifest_digest"] != registry.resolve(ref)
                    or key_hex(metadata["build_input"]["hash"]) != key_hex(entry["input_key"])):
                raise ValueError("Remote blank disk differs from the local build")
        return
    directory = root / kind
    if kind == "helpers":
        directory = root / "state/dante-helper-cache" / entry["input_key"]
        arch = entry["executables"][0]["architecture"]
    elif kind == "firmware":
        directory = directory / entry["name"]
        arch = "arm64"
    with tempfile.TemporaryDirectory(dir=root) as temp:
        digest = directory_layout(directory, Path(temp), kind, entry["input_key"], arch)
        if existing is None:
            RETRY.run(["oras", "cp", "--from-oci-layout", "--to-registry-config", registry.authfile,
                       temp + ":artifact", ref], check=True)
        if registry.resolve(ref) != digest:
            raise ValueError("Canonical artifact differs from local content: " + ref)


def standalone(root, repo, registry):
    report = json.loads((root / "reports/build.json").read_text())
    if report["registry"] != repo or report["publication_enabled"] is not True:
        raise ValueError("Standalone publication was not enabled for this registry")
    for device in report["devices"]:
        digest = device["digest"]
        upload_entry(root, {"kind": "devices", "expected_digest": digest,
                    "canonical_reference": repo + "/vmctl-devices:inputs-" + key_hex(digest)}, registry, "arm64")
    outputs = {item["sha256"]: item for item in report["executables"] if item["path"] != "bin/vm"}
    matched = set()
    for directory in (root / "state/dante-helper-cache").iterdir():
        binary = directory / "binary"
        if directory.is_symlink() or binary.is_symlink() or not binary.is_file():
            raise ValueError("Invalid helper cache entry")
        digest = file_digest(binary)
        if digest not in outputs:
            continue
        if (directory / "content.sha256").read_text().strip() != digest:
            raise ValueError("Corrupt helper cache entry")
        upload_entry(root, {"kind": "helpers", "input_key": directory.name, "executables": [outputs[digest]],
                    "canonical_reference": repo + "/vmctl-helpers:inputs-" + key_hex(directory.name)}, registry, "arm64")
        matched.add(digest)
    if matched != set(outputs):
        raise ValueError("Missing helper cache entries")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="command", required=True)
    check = commands.add_parser("validate")
    check.add_argument("repository")
    check.add_argument("tag")
    verify = commands.add_parser("verify")
    for name in ("root", "repository", "architecture"):
        verify.add_argument(name)
    arm = commands.add_parser("standalone")
    for name in ("root", "repository", "authfile"):
        arm.add_argument(name)
    upload_cmd = commands.add_parser("upload")
    for name in ("root", "repository", "tag", "authfile"):
        upload_cmd.add_argument(name)
    publish = commands.add_parser("publish")
    for name in ("root", "repository", "tag", "publisher_commit", "authfile", "output"):
        publish.add_argument(name)
    args = parser.parse_args()
    if args.command == "verify":
        verify_build(Path(args.root), args.repository, args.architecture)
        return
    if args.command == "standalone":
        standalone(Path(args.root).resolve(), args.repository, Registry(args.authfile))
        return
    validate(args.repository, args.tag)
    if args.command == "validate":
        return
    if args.command == "upload":
        upload(Path(args.root).resolve(), args.repository, args.tag, Registry(args.authfile))
        return
    if not re.fullmatch(r"[0-9a-f]{40}", args.publisher_commit):
        raise ValueError("Publisher must be resolved to a full commit")
    entries = inventory(Path(args.root), args.repository, args.tag)
    registry = Registry(args.authfile)
    report = {"version": 1, "complete": False, "publisher_commit": args.publisher_commit,
              "repository": args.repository, "bundle_tag": args.tag, "artifacts": [],
              "scope": "shared-runner-vmctl", "architecture": json.loads((Path(args.root) / "reports/build.json").read_text())["host_architecture"],
              "excluded": [{"kind": "provisioned-vm-disks", "reason": "Blank disks are included. Provisioned OS/scenario recipes require parent images, deployment inputs and guest execution; their KVM/vsock capabilities and TCG runtime are not guaranteed on shared runners"},
                           {"kind": "external-boot-firmware", "reason": "System and board firmware require external inputs. Source-supported mlx5 ARM64 option ROMs are included as firmware artifacts; native QEMU includes its upstream runtime firmware files"}]}
    output = Path(args.output)
    output.write_text(json.dumps(report, indent=2) + "\n")
    report["artifacts"] = alias_all(registry, entries)
    report["complete"] = True
    output.write_text(json.dumps(report, indent=2) + "\n")


if __name__ == "__main__":
    main()
