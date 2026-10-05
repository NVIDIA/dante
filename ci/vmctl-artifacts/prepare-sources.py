#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Verify and materialize the same source inventory used by DANTE's DPF archive."""
import argparse
import hashlib
import importlib.util
import json
from pathlib import Path, PurePosixPath
import re


def safe_path(value):
    if not isinstance(value, str) or not value or "\\" in value:
        raise ValueError("invalid snapshot path")
    path = PurePosixPath(value)
    if path.is_absolute() or any(part in ("", ".", "..") for part in value.split("/")):
        raise ValueError("invalid snapshot path: " + value)
    return path


def prepare(repository, destination):
    reference = repository / "src/dante/pkg/dsx/nico_vm/assets/reference"
    profile = repository / "src/dante/pkg/dsx/nico_dpf/assets"
    raw_manifest = (reference / "manifest.json").read_bytes()
    manifest = json.loads(raw_manifest)
    entries = manifest.get("files", [])
    if not entries:
        raise ValueError("snapshot inventory is empty")
    verified = {}
    # Verify every original byte before applying any import-path adaptation.
    for entry in entries:
        name, storage = safe_path(entry["path"]), safe_path(entry["storage"])
        if str(name) in verified:
            raise ValueError("duplicate snapshot path: " + str(name))
        source_root = profile if storage.parts[0] == "_dpf" else reference
        source = source_root.joinpath(*storage.parts[1:]) if storage.parts[0] == "_dpf" else source_root / storage
        resolved = source.resolve(strict=True)
        if not resolved.is_relative_to(source_root.resolve()) or source.is_symlink():
            raise ValueError("snapshot storage escapes its source tree")
        data = source.read_bytes()
        if not re.fullmatch(r"[0-9a-f]{64}", entry["sha256"]) or hashlib.sha256(data).hexdigest() != entry["sha256"]:
            raise ValueError("snapshot checksum mismatch: " + str(name))
        verified[str(name)] = data
    if destination.exists() and any(destination.iterdir()):
        raise ValueError("source destination must be empty")
    destination.mkdir(parents=True, exist_ok=True)
    rewritten = 0
    for name, original in verified.items():
        path = destination / name
        path.parent.mkdir(parents=True, exist_ok=True)
        data = original
        # Matches configure_device_modules in DANTE's adapter/configure.py.
        if path.suffix == ".go" or path.name == "go.mod":
            data = data.replace(b"github.com/nvidia-dev/vmctl", b"github.com/nvidia/dante/src/vm")
        rewritten += data != original
        path.write_bytes(data)
        executable = original.startswith(b"#!") or path.suffix in (".sh", ".py") or path.name == "build"
        path.chmod(0o755 if executable else 0o644)
    (destination / "dante-source-manifest.json").write_bytes(raw_manifest)
    (destination / "dante-source-manifest.json").chmod(0o644)
    adapter = destination / "dante"
    adapter.mkdir(exist_ok=True)
    # Reuse the actual deployment cache implementation and therefore its keys.
    helper = repository / "src/dante/pkg/dsx/nico_vm/assets/adapter/helper-cache.sh"
    (adapter / "helper-cache.sh").write_bytes(helper.read_bytes())
    (adapter / "helper-cache.sh").chmod(0o755)
    helper_adapter = helper.with_name("configure-helpers.py")
    (adapter / helper_adapter.name).write_bytes(helper_adapter.read_bytes())
    (adapter / helper_adapter.name).chmod(0o755)
    for name in ("bmc-completion.go.txt", "firmware-completion.go.txt", "nico-local-firmware-ack.service"):
        (adapter / name).write_bytes(helper_adapter.with_name(name).read_bytes())
        (adapter / name).chmod(0o644)
    spec = importlib.util.spec_from_file_location("configure_helpers", helper_adapter)
    module = importlib.util.module_from_spec(spec)
    # This directory is embedded into DANTE; importing must not create pyc
    # files that would contaminate the next source archive.
    exec(compile(helper_adapter.read_bytes(), str(helper_adapter), "exec"), module.__dict__)
    module.configure(destination)
    return {
        "verified_files": len(verified),
        "rewritten_files": rewritten,
        "manifest_sha256": hashlib.sha256(raw_manifest).hexdigest(),
        "snapshot_sha256": manifest.get("snapshot_sha256"),
        "source_directory": str(destination),
    }


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--repository", type=Path, required=True)
    parser.add_argument("--output", type=Path, required=True)
    parser.add_argument("--report", type=Path, required=True)
    args = parser.parse_args()
    report = prepare(args.repository.resolve(), args.output.resolve())
    args.report.parent.mkdir(parents=True, exist_ok=True)
    args.report.write_text(json.dumps(report, indent=2) + "\n")


if __name__ == "__main__":
    main()
