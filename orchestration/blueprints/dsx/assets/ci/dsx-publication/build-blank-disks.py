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
    return [("dpf-host-arm64", prepared / "examples/nico-local-dpf/host", {"nico_host_arch": "aarch64"})]



def read_manifest(archive):
    def read(stream):
        member = stream.next()
        if not member or member.name != "manifest.json" or not member.isfile() or member.size > 1024 * 1024:
            raise ValueError("Invalid exported VM image manifest")
        return json.load(stream.extractfile(member))

    with archive.open("rb") as source:
        zstd = source.read(4) == bytes.fromhex("28 b5 2f fd")
    if zstd:
        with subprocess.Popen(["zstd", "-dc", "--", str(archive)], stdout=subprocess.PIPE) as decoder:
            with decoder.stdout as output:
                with tarfile.open(fileobj=output, mode="r|") as stream:
                    metadata = read(stream)
                while output.read(1 << 20):
                    pass
            if decoder.wait():
                raise ValueError("Invalid zstd VM image export")
    else:
        with tarfile.open(archive, "r:*") as stream:
            metadata = read(stream)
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
