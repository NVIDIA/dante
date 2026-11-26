#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Compile the selected vmctl native QEMU publisher without changing its source."""
import argparse
from pathlib import Path
import shutil
import subprocess


def prepare(repository, work):
    source = repository / "src/vm"
    module = work / "qemu-publisher-source"
    shutil.copytree(source, module, ignore=shutil.ignore_patterns(".git", "__pycache__"))
    command = module / "cmd/ci-publish-native-qemu"
    command.mkdir(parents=True)
    cache_source = (source / "internal/nativeqemu/cache.go").read_text()
    if cache_source.count("package nativeqemu\n") != 1:
        raise ValueError("Selected vmctl native-QEMU cache implementation has changed")
    (command / "cache.go").write_text(cache_source.replace("package nativeqemu\n", "package main\n", 1))
    adapter = Path(__file__).with_name("native-qemu") / "main.go.txt"
    shutil.copyfile(adapter, command / "main.go")
    shutil.copyfile(adapter.with_name("lifecycle.go.txt"), command / "lifecycle.go")
    return module


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    for name in ("repository", "work", "registry"):
        parser.add_argument(name)
    args = parser.parse_args()
    work = Path(args.work).resolve()
    module = prepare(Path(args.repository).resolve(), work)
    binary = work / "native-qemu-publish"
    subprocess.run(["go", "build", "-mod=readonly", "-trimpath", "-buildvcs=false", "-o", str(binary),
                    "./cmd/ci-publish-native-qemu"], cwd=module, check=True)
    subprocess.run([str(binary), str(work), args.registry, str(work / "reports/native-qemu.json")], check=True)


if __name__ == "__main__":
    main()
