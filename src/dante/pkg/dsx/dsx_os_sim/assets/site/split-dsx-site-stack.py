#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Split the DSX site manifest into independent role stacks, plus a fabric stack for the
site-* guests (the DANTE fabric router) when the topology has them."""

from __future__ import annotations

import argparse
import re
from pathlib import Path


VM_HEADER = re.compile(r"^  ([a-z0-9-]+):$")
ROLES = ("csc", "dhs", "dh", "dh2", "dh3")
# Computes 2 and 3 (dh2, dh3) exist only in the ARM stack.
OPTIONAL_ROLES = ("dh2", "dh3")
FABRIC_PREFIX = "site-"


def vm_blocks(source: str) -> dict[str, list[str]]:
    lines = source.splitlines(keepends=True)
    try:
        start = lines.index("vms:\n") + 1
    except ValueError as error:
        raise SystemExit("stack manifest has no vms section") from error

    blocks: dict[str, list[str]] = {}
    name: str | None = None
    for line in lines[start:]:
        match = VM_HEADER.match(line.rstrip("\n"))
        if match:
            name = match.group(1)
            if name in blocks:
                raise SystemExit(f"duplicate VM: {name}")
            blocks[name] = [line]
        elif name is not None:
            blocks[name].append(line)
    return blocks


def volume_lines(source: str) -> list[str]:
    lines = source.splitlines(keepends=True)
    if "volumes:\n" not in lines:
        return []
    volumes = []
    for line in lines[lines.index("volumes:\n") + 1:]:
        if not line.startswith("  "):
            break
        volumes.append(line)
    return volumes


def device_blocks(source: str) -> dict[str, list[str]]:
    """Top-level native device definitions (vmctl stack 0.6), keyed by name."""
    lines = source.splitlines(keepends=True)
    if "devices:\n" not in lines:
        return {}
    blocks: dict[str, list[str]] = {}
    name: str | None = None
    for line in lines[lines.index("devices:\n") + 1:]:
        if line.strip() and not line.startswith("  "):
            break
        match = VM_HEADER.match(line.rstrip("\n"))
        if match:
            name = match.group(1)
            blocks[name] = [line]
        elif name is not None and line.strip():
            blocks[name].append(line)
    return blocks


def main() -> None:
    parser = argparse.ArgumentParser()
    parser.add_argument("source", type=Path)
    parser.add_argument("output_dir", type=Path)
    args = parser.parse_args()

    source = args.source.read_text()
    blocks = vm_blocks(source)
    volumes = volume_lines(source)
    devices = device_blocks(source)
    args.output_dir.mkdir(parents=True, exist_ok=True)
    assigned = [name for name in blocks if name.startswith(tuple(f"{role}-" for role in ROLES))]
    fabric = [name for name in blocks if name.startswith(FABRIC_PREFIX)]
    unassigned = sorted(set(blocks) - set(assigned) - set(fabric))
    if unassigned:
        raise SystemExit(f"VMs belong to no stack: {', '.join(unassigned)}")
    stale = args.output_dir / "stack-fabric.yaml"
    if fabric:
        output = 'version: "0.4"\nname: dsx-site-fabric\n\nvms:\n'
        output += "".join("".join(blocks[name]) for name in fabric).rstrip() + "\n"
        stale.write_text(output)
    elif stale.exists():
        stale.unlink()
    for role in ROLES:
        prefix = f"{role}-"
        names = [name for name in blocks if name.startswith(prefix)]
        if not names and role in OPTIONAL_ROLES:
            (args.output_dir / f"stack-{role}.yaml").unlink(missing_ok=True)
            continue
        if len(names) != 4:
            raise SystemExit(f"role {role} has {len(names)} VMs; expected 4")
        # A role whose VMs attach native devices carries those devices and needs stack format 0.6.
        role_text = "".join("".join(blocks[name]) for name in names)
        used = [device for device in devices if re.search(rf"source: {re.escape(device)}\b", role_text)]
        output = f'version: "{"0.6" if used else "0.4"}"\nname: dsx-site-{role}\n\n'
        if used:
            output += "devices:\n" + "".join("".join(devices[device]) for device in used) + "\n"
        # Device uplinks must name a network of their own stack: the shared networks stack's, as external.
        uplinks = sorted(set(re.findall(r"\{[^}]*\bsource: [^}]*\bnetwork: ([\w-]+)", role_text)))
        if uplinks:
            output += "networks:\n" + "".join(f"  {name}: {{external: true, name: {name}}}\n" for name in uplinks) + "\n"
        role_volumes = [line for line in volumes if line.startswith(f"  {prefix}")]
        if role_volumes:
            output += "volumes:\n" + "".join(role_volumes) + "\n"
        output += "vms:\n"
        output += "".join("".join(blocks[name]) for name in names).rstrip() + "\n"
        (args.output_dir / f"stack-{role}.yaml").write_text(output)


if __name__ == "__main__":
    main()
