#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Boot csc-host from the NVKE node image: rewrite csc-host's image in a dsx-site stack manifest, in place, and name
the node csc-host (VM_NODE_NAME, which the image's first boot sets as the host name). Every other guest is unchanged.
"""

from __future__ import annotations

import re
import sys
from pathlib import Path

GENERIC = "nico-local/node-arm64"


def main() -> None:
    if len(sys.argv) != 3:
        raise SystemExit("usage: use-nvke-csc-host.py STACK IMAGE")
    path, image = Path(sys.argv[1]), sys.argv[2]
    if not re.fullmatch(r"[a-z0-9][a-z0-9._/-]*", image):
        raise SystemExit(f"invalid image name: {image}")
    lines = path.read_text().splitlines(keepends=True)
    try:
        start = lines.index("  csc-host:\n")
    except ValueError as error:
        raise SystemExit("the stack has no csc-host") from error
    end = next((i for i in range(start + 1, len(lines)) if re.match(r"^  \S", lines[i]) or re.match(r"^\S", lines[i])),
               len(lines))
    block = lines[start:end]
    images = [i for i, line in enumerate(block) if line.strip().startswith("image:")]
    if len(images) != 1 or block[images[0]].strip() not in (f"image: {GENERIC}", f"image: {image}"):
        raise SystemExit(f"csc-host's image is not {GENERIC}")
    block[images[0]] = f"    image: {image}\n"
    if not any(line.strip().startswith("VM_NODE_NAME:") for line in block):
        envs = [i for i, line in enumerate(block) if line == "    env:\n"]
        if len(envs) != 1:
            raise SystemExit("csc-host has no env section")
        block.insert(envs[0] + 1, "      VM_NODE_NAME: {value: csc-host}\n")
    path.write_text("".join(lines[:start] + block + lines[end:]))


if __name__ == "__main__":
    main()
