#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Import source inputs from the NICo DPF example without invoking Git.

Go inputs use .txt on disk so they are embedded data, not DANTE Go packages.
The archive restores their original names. DANTE adapters live outside this
snapshot and are never overwritten by an import.
"""

import argparse
import hashlib
import json
from pathlib import Path
import re

ROOTS = (
    "examples/nico-local-dpf", "library/nico", "library/bmc",
    "library/network/tor", "library/roots/ubuntu-26.04-amd64",
    "library/roots/ubuntu-26.04-arm64", "library/agents/vmctl",
    "library/roots/ubuntu-24.04-arm64", "devices/mlx5", "devices/power_reset_controller",
    "scripts/require-library-kvm.sh", "go.mod", "go.sum",
    "library/bmc/bmc-mock/persistent-accounts.patch",
)
EXCLUDED = {"output", "node_modules", ".git", "__pycache__", "testdata", "diagrams", "hbn-fidelity", "cni-attachment"}
EXCLUDED_FILES = {"packer-manifest.json"}
EXCLUDED_PATHS = {"stock/examples/nico-local/rshim/profile-test.py", "library/nico/lab/Image.pkr.hcl", "library/nico/lab/provision.sh", "library/nico/lab/build-go-tools.sh", "examples/nico-local-dpf/prepare.sh", "examples/nico-local-dpf/test.sh", "examples/nico-local-dpf/verify-installer-media.sh", "library/nico/lab/publish-dpu-image.sh", "library/nico/lab/boot-artifacts/disk-imaging.sh", "library/bmc/provision.sh", "library/bmc/run-bmc-mock.sh", "library/bmc/vm-bmc-mock.service"}
# DANTE supplies NICo images through build-nico-images; these vmctl recipes are unused.
EXCLUDED_TREES = ("examples/nico-local-dpf/base", "examples/nico-local-dpf/dpu-target", "examples/nico-local-dpf/src/firmware-installer", "examples/nico-local-dpf/src/firmware-media", "examples/nico-local-dpf/src/hardware-init", "examples/nico-local-dpf/src/installer-media", "examples/nico-local-dpf/src/internal/installermedia", "library/nico/images", "library/nico/images-arm64",
                  "library/bmc/bmc-mock", "library/bmc/build", "library/bmc/arm64", "examples/nico-local-dpf/bmc")
IMPORT = re.compile(rb'"github.com/nvidia-dev/vmctl/([^"\s]+)"')


def source_files(root, relative):
    candidate = root / relative
    if not candidate.exists():
        raise ValueError(f"missing reference input: {relative}")
    for item in sorted(candidate.rglob("*") if candidate.is_dir() else [candidate]):
        name = item.relative_to(root)
        if any(part in EXCLUDED for part in name.parts) or item.name in EXCLUDED_FILES or not item.is_file():
            continue
        if name.is_relative_to("examples/nico-local-dpf/dpu") and item.suffix not in {".jq", ".awk"} and item.name != "wait-dpf-health.sh":
            continue
        if str(name) in EXCLUDED_PATHS:
            continue
        if any(name.is_relative_to(tree) for tree in EXCLUDED_TREES) and str(name) != "library/bmc/bmc-mock/persistent-accounts.patch":
            continue
        if item.name.endswith("_test.go"):
            # Keep the boot-network regression suite alongside its embedded
            # source. Upstream device suites are tested in the runtime module.
            if str(name.parent) not in {
                "examples/nico-local-dpf/src/dhcp-relay",
            } or item.name.endswith("_repro_test.go"):
                continue
        if "tests" in name.parts and str(name) != "examples/nico-local-dpf/tests/static-dpf-flavor/test.sh":
            continue
        if item.suffix == ".md":
            continue
        if item.suffix in {".png", ".svg", ".qcow2", ".vmi", ".fd", ".pyc"}:
            continue
        if not item.resolve().is_relative_to(root):
            raise ValueError(f"reference input escapes source directory: {name}")
        content = item.read_bytes()
        if b"\0" in content:
            raise ValueError(f"binary input cannot enter the source snapshot: {name}")
        yield str(name), content


def collect(root, roots=ROOTS):
    files = {}
    pending = list(roots)
    visited = set()
    while pending:
        relative = pending.pop()
        if relative in visited:
            continue
        visited.add(relative)
        for name, content in source_files(root, relative):
            files[name] = content
            if name.endswith(".go"):
                pending.extend(match.decode() for match in IMPORT.findall(content))
    return files


def runtime_path(name):
    return name in {"go.mod", "go.sum"} or name.startswith(("devices/", "pkg/", "internal/"))


def refresh_runtime(source, destination, profile):
    """Refresh device/SDK inputs while preserving the verified profile snapshot."""
    manifest = json.loads((destination / "manifest.json").read_text())
    files = {}
    roots = {"devices/mlx5", "devices/rshim", "devices/power_reset_controller", "pkg/device", "go.mod", "go.sum"}
    for entry in manifest["files"]:
        name, storage = entry["path"], entry["storage"]
        if name == "LICENSE":
            # DANTE's root license covers the imported Apache-2.0 source.
            continue
        target = (destination_path(profile, storage.removeprefix("_dpf/"))
                  if storage.startswith("_dpf/") else destination_path(destination, storage))
        content = target.read_bytes()
        if hashlib.sha256(content).hexdigest() != entry["sha256"]:
            raise ValueError(f"snapshot checksum mismatch: {name}")
        if runtime_path(name):
            if name.startswith("internal/"):
                roots.add(str(Path(name).parent))
        else:
            files[name] = content
    files.update(collect(source, roots))
    return files, manifest


def storage_name(name):
    if name == "examples/nico-local-dpf/vm.yaml":
        return "_dpf/vm.yaml"
    for source, target in (("examples/nico-local-dpf/dpu/", "dpu/"),
                           ("examples/nico-local-dpf/dpu-target/", "dpu-target/"),
                           ("library/dpu/", "base/")):
        if name.startswith(source):
            name = "_dpf/" + target + name.removeprefix(source)
            break
    return name + ".txt" if name.endswith(".go") or Path(name).name in {"go.mod", "go.sum"} else name


def destination_path(destination, name):
    relative = Path(name)
    if relative.is_absolute() or ".." in relative.parts or str(relative) in {"", "."}:
        raise ValueError(f"invalid snapshot destination: {name}")
    target = destination / relative
    if not target.resolve().is_relative_to(destination.resolve()) or target.is_symlink():
        raise ValueError(f"snapshot destination escapes its directory: {name}")
    return target


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("source", type=Path)
    parser.add_argument("--check", action="store_true")
    parser.add_argument("--revision", help="Full source commit of the committed archive being imported")
    parser.add_argument("--runtime-only", action="store_true",
                        help="Refresh devices and their runtime dependencies, preserving the current profile inputs")
    parser.add_argument("--examples-source", type=Path,
                        help="Extracted vmctl-examples source for stock BFB provisioning")
    parser.add_argument("--library-source", type=Path,
                        help="Extracted vmctl-library source for native devices and platform configuration")
    parser.add_argument("--examples-revision")
    parser.add_argument("--library-revision")
    args = parser.parse_args()
    if args.revision and not re.fullmatch(r"[0-9a-f]{40}", args.revision):
        parser.error("--revision must be a full lowercase commit hash")
    if args.runtime_only and not args.revision:
        parser.error("--runtime-only requires --revision")
    for name in ("examples", "library"):
        source, revision = getattr(args, name + "_source"), getattr(args, name + "_revision")
        if bool(source) != bool(revision) or (revision and not re.fullmatch(r"[0-9a-f]{40}", revision)):
            parser.error(f"--{name}-source and a full --{name}-revision are required together")
    if bool(args.examples_source) != bool(args.library_source):
        parser.error("stock BFB import requires both examples and library sources")
    destination = Path(__file__).resolve().parents[1] / "pkg/dsx/nico_vm/assets/reference"
    profile = destination.parents[2] / "nico_dpf/assets"
    previous_manifest = {}
    if args.runtime_only:
        files, previous_manifest = refresh_runtime(args.source.resolve(), destination, profile)
    else:
        files = collect(args.source.resolve())
    if args.examples_source:
        files.update(collect(args.source.resolve(), {"internal/installermedia", "internal/subprocess"}))
        files = {name: content for name, content in files.items() if not name.startswith("stock/")}
        for relative in ("examples/nico-local", "examples/dpf", "examples/rshim"):
            files.update(("stock/" + name, content)
                         for name, content in source_files(args.examples_source.resolve(), relative))
        for name, content in source_files(args.library_source.resolve(), "library/dpu/build"):
            files["stock/" + name] = content
        # Native devices belong to the split library. Resolve their SDK imports
        # against core while keeping the exact library-owned implementation.
        for relative in ("devices/mlx5", "devices/power_reset_controller"):
            files.update(source_files(args.library_source.resolve(), relative))
    entries = [dict(path=name, storage=storage_name(name), sha256=hashlib.sha256(content).hexdigest())
               for name, content in sorted(files.items())]
    inventory = json.dumps(entries, sort_keys=True, separators=(",", ":")).encode()
    manifest = {
        "source": "vmctl examples/nico-local-dpf and runtime dependencies",
        "snapshot_sha256": hashlib.sha256(inventory).hexdigest(),
        "files": entries,
    }
    if args.runtime_only:
        if "source_revision" in previous_manifest:
            manifest["source_revision"] = previous_manifest["source_revision"]
        manifest["runtime_source_revision"] = args.revision
    elif args.revision:
        manifest["source_revision"] = args.revision
    if args.examples_source:
        manifest["stock_examples_revision"] = args.examples_revision
        manifest["library_source_revision"] = args.library_revision
    payloads = {storage_name(name): content for name, content in files.items()}
    payloads["manifest.json"] = (json.dumps(manifest, indent=2) + "\n").encode()
    previous = destination / "manifest.json"
    old_files = set()
    if previous.exists():
        old_files = {entry["storage"] for entry in json.loads(previous.read_text())["files"]}
    targets = {name: destination_path(profile, name.removeprefix("_dpf/"))
               if name.startswith("_dpf/") else
               destination_path(destination, name)
               for name in payloads.keys() | old_files}
    if args.check:
        changed = [name for name, content in payloads.items()
                   if not targets[name].is_file() or targets[name].read_bytes() != content]
        removed = old_files - payloads.keys()
        if changed or removed:
            raise SystemExit(f"reference differs: {len(changed)} changed/new, {len(removed)} removed")
    else:
        for name, content in payloads.items():
            target = targets[name]
            target.parent.mkdir(parents=True, exist_ok=True)
            target.write_bytes(content)
        for name in old_files - payloads.keys():
            targets[name].unlink(missing_ok=True)
    print(f"NICo DPF source snapshot: {len(files)} files, {manifest['snapshot_sha256']}")


if __name__ == "__main__":
    main()
