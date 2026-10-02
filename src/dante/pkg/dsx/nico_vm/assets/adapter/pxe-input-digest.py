#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Hash generated-image inputs without including workspace-specific paths."""
import hashlib
import os
from pathlib import Path
import subprocess
import sys

digest = hashlib.sha256()


def file(label, path):
    digest.update(label.encode() + b"\0")
    with Path(path).open("rb") as data:
        for block in iter(lambda: data.read(1024 * 1024), b""):
            digest.update(block)


snapshot = Path(os.environ["DANTE_DPF_SOURCE"])
file("snapshot", snapshot / "dante-source-manifest.json")
for path in sorted((snapshot / "dante").glob("*")):
    if path.is_file() and path.name != "pxe-builder-source.sh":
        file(path.name, path)
mode, base = sys.argv[1:3]
digest.update((mode + "\0" + base + "\0").encode())
if mode == "static":
    source, assets, scout = map(Path, sys.argv[3:6])
    digest.update(subprocess.check_output(["git", "-C", str(source), "rev-parse", "HEAD"]))
    # Tracked source, submodule commits, and local edits affect the generated PXE.
    digest.update(subprocess.check_output(["git", "-C", str(source), "submodule", "status", "--recursive"]))
    digest.update(subprocess.check_output(["git", "-C", str(source), "diff", "--binary", "HEAD", "--", "pxe"]))
    file("scout", scout)
    for path in sorted(assets.rglob("*")):
        # The pinned PXE recipe writes this output back into the asset tree.
        # Hashing it would make each build invalidate its own cached inputs.
        if path.is_file() and path.relative_to(assets).as_posix() != "dpu-installer-template.img":
            file(str(path.relative_to(assets)), path)
else:
    digest.update(sys.argv[3].encode())
    for index, path in enumerate(sys.argv[4:]):
        file(f"archive-{index}", path)
print(digest.hexdigest()[:32])
