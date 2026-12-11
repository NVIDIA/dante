#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Attach a simulated GPU tray to the hosts of the named data hall units of the DSX site stack.

  simulated-gpus-stack.py STACK UNIT [UNIT ...]

Each unit (dh, dh2, dh3) gets one tray of vmctl-library's nvidia_gpu device: four PCI functions with the identity of a
GB200 GPU, bound to the unit's host. The trays share one rack; a tray's slot is its unit's number in the site (the
fourth octet of the unit's MAC addresses), and its tray index is one less. The GPUs' NVLinks are not simulated, so the
bindings name no network. The stack is rewritten in place; every other line stays as it is.
"""

from __future__ import annotations

import sys
from pathlib import Path

# Every tray is in one rack. GPUs report at most 13 characters.
CHASSIS_SERIAL = "DSXSIMRACK001"
# The unit's number in the site, as in its MAC addresses 02:00:00:0N:00:xx.
UNIT_NUMBERS = {"dh": 3, "dh2": 4, "dh3": 5}
GPUS_PER_TRAY = 4
DEVICE_BUILD = "../../../dante-vm/devices/nvidia_gpu"


def fail(message: str) -> None:
    raise SystemExit(f"simulated-gpus-stack: {message}")


def tray_device(unit: str) -> list[str]:
    number = UNIT_NUMBERS[unit]
    return [
        f"  {unit}-gpu-tray:\n",
        "    parameters:\n",
        f'      chassis_serial: "{CHASSIS_SERIAL}"\n',
        f'      slot_number: "{number}"\n',
        f'      tray_index: "{number - 1}"\n',
        '      host_id: "1"\n',
        f"    build: {DEVICE_BUILD}\n",
    ]


def attach(lines: list[str], units: list[str]) -> list[str]:
    try:
        devices_end = lines.index("networks:\n")
    except ValueError:
        fail("the stack has no networks section after its devices")
    if "devices:\n" not in lines[:devices_end]:
        fail("the stack has no devices section")
    # The device definitions end before the blank line that separates them from the networks.
    while devices_end > 0 and not lines[devices_end - 1].strip():
        devices_end -= 1
    output = lines[:devices_end]
    for unit in units:
        if f"  {unit}-gpu-tray:\n" in lines:
            fail(f"the stack already has a GPU tray for {unit}")
        output += tray_device(unit)
    rest = lines[devices_end:]
    for unit in units:
        # The host's last binding. Bindings take PCI slots in name order, and tray_gpu0..3 sort after board_power and
        # nic, so the host's NIC keeps its slot.
        nic = f"      nic: {{source: {unit}-mlx5, port: host}}\n"
        if rest.count(nic) != 1:
            fail(f"the stack has no host NIC binding for {unit}")
        at = rest.index(nic) + 1
        rest[at:at] = [f"      tray_gpu{gpu}: {{source: {unit}-gpu-tray, port: gpu{gpu}}}\n" for gpu in range(GPUS_PER_TRAY)]
    return output + rest


def main() -> None:
    if len(sys.argv) < 3:
        fail("usage: simulated-gpus-stack.py STACK UNIT [UNIT ...]")
    stack, units = Path(sys.argv[1]), sys.argv[2:]
    for unit in units:
        if unit not in UNIT_NUMBERS:
            fail(f"{unit!r} is not a data hall unit ({', '.join(UNIT_NUMBERS)})")
    if len(set(units)) != len(units):
        fail("a unit is named twice")
    stack.write_text("".join(attach(stack.read_text().splitlines(keepends=True), units)))


if __name__ == "__main__":
    main()
