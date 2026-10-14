#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Publish the complete standalone sparse-disk recipe catalog without booting VMs."""
import argparse
import json
from pathlib import Path
import shutil
import subprocess
import tarfile


def catalog(repository, prepared):
    assets = repository / "src/dante/pkg/dsx/nico_vm/assets"
    return [
        ("legacy-blank-host", assets / "nico-local/blank-host", {}),
        ("legacy-dpu-target", assets / "nico-local/dpu-target", {}),
        ("dpf-dpu-target", prepared / "examples/nico-local-dpf/dpu-target", {}),
        ("dpf-host-amd64", prepared / "examples/nico-local-dpf/host", {"nico_host_arch": "x86_64"}),
        ("dpf-host-arm64", prepared / "examples/nico-local-dpf/host", {"nico_host_arch": "aarch64"}),
    ]


def read_manifest(archive):
    with tarfile.open(archive, "r:*") as stream:
        member = stream.getmember("manifest.json")
        if not member.isfile() or member.size > 1024 * 1024:
            raise ValueError("Invalid exported VM image manifest")
        metadata = json.load(stream.extractfile(member))
    if metadata.get("schema") != "vm.image/v2" or len(metadata.get("layers", [])) != 1:
        raise ValueError("A standalone blank-disk artifact is required")
    if not metadata.get("source", {}).get("buildInput", {}).get("hash"):
        raise ValueError("Blank disk must retain its input-addressed build identity")
    return metadata


def build(repository, work):
    # Use the same recipe adaptation as DANTE's copied deployment recipes,
    # including instance SSH identity, rather than inventing a separate key.
    adapter = repository / "src/dante/pkg/dsx/nico_vm/assets/adapter/configure-vm-cache.py"
    namespace = {"__name__": "blank_disk_recipe_adapter"}
    exec(compile(adapter.read_bytes(), str(adapter), "exec"), namespace)
    vm = work / "bin/vm"
    state = work / "state"
    images = []
    for name, original, arguments in catalog(repository, work / "source"):
        recipe = work / "blank-disks" / name
        shutil.copytree(original, recipe)
        text = (recipe / "Image.pkr.hcl").read_text()
        if 'source "file"' not in text or 'source "qemu"' in text or 'provisioner ' in text:
            raise ValueError("Blank-disk catalog entry changed into a guest build: " + name)
        namespace["configure_recipe"](recipe / "Image.pkr.hcl")
        tag = "bundle/" + name
        command = [str(vm), "--state-dir", str(state), "image", "build", "-t", tag]
        for key, value in sorted(arguments.items()):
            command += ["--arg", key + "=" + value]
        subprocess.run(command + [str(recipe)], cwd=state, check=True)
        archive = work / "blank-disks" / (name + ".tar")
        subprocess.run([str(vm), "--state-dir", str(state), "image", "export", "--output", str(archive), tag],
                       cwd=state, check=True)
        metadata = read_manifest(archive)
        architecture = {"x86_64": "amd64", "aarch64": "arm64"}[metadata["layers"][0]["hardware"]["arch"]]
        images.append({"name": name, "input_key": metadata["source"]["buildInput"]["hash"],
                       "image_hash": metadata["topHash"], "platform": "linux/" + architecture,
                       "virtual_size_bytes": metadata["layers"][0]["virtualSizeBytes"], "guest_boot_required": False})
        archive.unlink()
    (work / "reports/blank-disks.json").write_text(json.dumps(images, indent=2) + "\n")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("repository", type=Path)
    parser.add_argument("work", type=Path)
    args = parser.parse_args()
    build(args.repository.resolve(), args.work.resolve())


if __name__ == "__main__":
    main()
