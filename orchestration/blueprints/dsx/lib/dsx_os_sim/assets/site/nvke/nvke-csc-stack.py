#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Write the site stack with csc-host on the NVKE node image (csc_host_os: nvke).

  nvke-csc-stack.py STACK OUTPUT IMAGE NODE_NAME

Only csc-host changes: its image, a static management address (10.44.0.13/24 through 10.44.0.1, the address
configure-dsx-site-network.sh gives it) in place of DHCP, and its node name. Every other VM is copied unchanged.
"""

from __future__ import annotations

import re
import sys
from pathlib import Path

VM_HEADER = re.compile(r"^  ([a-z0-9-]+):$")
NODE_NAME = re.compile(r"^[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?$")
IMAGE = re.compile(r"^[a-z0-9][a-z0-9._/-]*$")
DEFAULT_IMAGE = "    image: nico-local/node-arm64\n"
MANAGEMENT_DHCP = '      ENDPOINT_MANAGEMENT_DHCP: {value: "true"}\n'
MANAGEMENT_ADDRESS = "10.44.0.13/24"
MANAGEMENT_GATEWAY = "10.44.0.1"


def rewrite(source: str, image: str, node_name: str) -> str:
    if not IMAGE.match(image):
        raise SystemExit(f"invalid image tag: {image}")
    if not NODE_NAME.match(node_name):
        raise SystemExit(f"invalid node name: {node_name}")
    lines = source.splitlines(keepends=True)
    try:
        start = lines.index("vms:\n") + 1
    except ValueError as error:
        raise SystemExit("stack manifest has no vms section") from error
    begin = end = None
    for index in range(start, len(lines)):
        match = VM_HEADER.match(lines[index].rstrip("\n"))
        if match and begin is None and match.group(1) == "csc-host":
            begin = index
        elif begin is not None and (match or not lines[index].startswith("    ")):
            end = index
            break
    if begin is None:
        raise SystemExit("stack manifest has no csc-host")
    if end is None:
        end = len(lines)
    block = lines[begin:end]
    if block.count(DEFAULT_IMAGE) != 1:
        raise SystemExit("csc-host does not use nico-local/node-arm64 exactly once")
    if block.count(MANAGEMENT_DHCP) != 1:
        raise SystemExit("csc-host does not take its management address by DHCP")
    out: list[str] = []
    for line in block:
        if line == DEFAULT_IMAGE:
            out.append(f"    image: {image}\n")
        elif line == MANAGEMENT_DHCP:
            out.append(f'      ENDPOINT_MANAGEMENT_ADDRESS: {{value: "{MANAGEMENT_ADDRESS}"}}\n')
            out.append(f'      ENDPOINT_MANAGEMENT_GATEWAY: {{value: "{MANAGEMENT_GATEWAY}"}}\n')
            out.append(f"      VM_NODE_NAME: {{value: {node_name}}}\n")
        else:
            out.append(line)
    return "".join(lines[:begin] + out + lines[end:])


def main(argv: list[str]) -> None:
    if len(argv) != 5:
        raise SystemExit(__doc__.strip())
    source, output, image, node_name = argv[1:]
    Path(output).write_text(rewrite(Path(source).read_text(encoding="utf-8"), image, node_name), encoding="utf-8")


if __name__ == "__main__":
    main(sys.argv)
