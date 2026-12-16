#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Build an inactive runtime through vmctl and check its public inventory."""
import hashlib
import json
from pathlib import Path
import re
import subprocess
import sys


def verify(directory, arch):
    manifest = directory / "vmctl-runtime.json"
    if manifest.is_symlink():
        raise ValueError("Invalid QEMU manifest")
    metadata = json.loads(manifest.read_text())
    key = metadata["build_id"]
    if (not re.fullmatch("[0-9a-f]{64}", key) or metadata["host_architecture"] != arch
            or not metadata["version"] or not metadata["files"]):
        raise ValueError("Invalid QEMU runtime identity")
    files = {}
    for path in directory.rglob("*"):
        if path == manifest:
            continue
        if path.is_symlink():
            target = path.readlink()
            if target.is_absolute() or not path.resolve(strict=True).is_relative_to(directory):
                raise ValueError("Unsafe QEMU symlink")
            data = b"symlink:" + bytes(target)
        elif path.is_dir():
            continue
        elif path.is_file():
            data = path.read_bytes()
        else:
            raise ValueError("Unexpected QEMU file")
        files[path.relative_to(directory).as_posix()] = hashlib.sha256(data).hexdigest()
    if files != metadata["files"]:
        raise ValueError("QEMU runtime inventory mismatch")
    return {"verified": True, "platform": "linux/" + arch, "input_key": "sha256:" + key,
            "qemu_version": metadata["version"]}


def build(work, arch):
    output = work / "qemu-builds"
    output.mkdir()
    result = subprocess.run([work / "bin/vm", "host", "qemu-build", output],
                            stdout=subprocess.PIPE, text=True, check=True)
    directory = Path(result.stdout.strip()).resolve(strict=True)
    if directory.parent != output:
        raise ValueError("Unexpected QEMU runtime directory")
    report = verify(directory, arch)
    directory.rename(work / "native-qemu")
    (work / "reports/native-qemu.json").write_text(json.dumps(report) + "\n")


if __name__ == "__main__":
    build(Path(sys.argv[1]).resolve(), sys.argv[2])
