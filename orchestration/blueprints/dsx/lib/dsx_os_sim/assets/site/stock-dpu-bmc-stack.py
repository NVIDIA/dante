#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Print the DSX site manifest with the chosen DPF units' DPU BMCs on stock BlueField-3 BMC firmware.

For each unit (dhs, dh, dh2, dh3) the simulated BMC guest is replaced by vmctl's bluefield3-bmc board booting the
vendor flash, as in the stock DPU BMC of DANTE's nico-local-dpf stack: the unit's RShim device becomes the BMC's USB
RShim, a BlueField FRU device answers the firmware's I2C and IPMB inventory, and the BMC keeps its OOB NIC and MAC.
Units that are not named, and every other machine, are printed unchanged. With no unit the output is the input.

The stock BMC has no power_target: vmctl has no path from that firmware to its DPU's power.
"""

from __future__ import annotations

import argparse
import re
import sys
from pathlib import Path


UNITS = ("dhs", "dh", "dh2", "dh3")
TOP_LEVEL = re.compile(r"^([a-z]+):\s*$")
ENTRY = re.compile(r"^  ([a-z0-9-]+):\s*$")
MAC = r"([0-9a-f]{2}(?::[0-9a-f]{2}){5})"
LARGE_FIFO_KIB = 128
# The firmware inventory the FRU device's fw_info record reports, and the stock BFB pin key each value comes from.
VERSIONS = ("uefi", "bsp", "atf", "os", "ofed", "nic")
PRINTABLE = re.compile(r"[ -~]+")


def fail(message: str) -> None:
    raise SystemExit(f"stock-dpu-bmc-stack: {message}")


def sections(lines: list[str]) -> dict[str, tuple[int, int]]:
    """The line range [start, end) of each top-level section, header included."""
    starts = [(match.group(1), index) for index, line in enumerate(lines) if (match := TOP_LEVEL.match(line))]
    ranges = {}
    for position, (name, start) in enumerate(starts):
        end = starts[position + 1][1] if position + 1 < len(starts) else len(lines)
        ranges[name] = (start, end)
    return ranges


def entries(lines: list[str], start: int, end: int) -> dict[str, tuple[int, int]]:
    """The line range [start, end) of each two-space entry in a section."""
    found: list[tuple[str, int]] = []
    for index in range(start + 1, end):
        if match := ENTRY.match(lines[index]):
            if any(name == match.group(1) for name, _ in found):
                fail(f"duplicate entry {match.group(1)}")
            found.append((match.group(1), index))
    ranges = {}
    for position, (name, first) in enumerate(found):
        last = found[position + 1][1] if position + 1 < len(found) else end
        # Blank lines and comments before the next entry belong to that entry, not to this one.
        while last > first + 1 and (not lines[last - 1].strip() or lines[last - 1].lstrip().startswith("#")):
            last -= 1
        ranges[name] = (first, last)
    return ranges


def one(pattern: str, block: list[str], what: str) -> str:
    matches = [match.group(1) for line in block if (match := re.search(pattern, line))]
    if len(matches) != 1:
        fail(f"expected one {what}, found {len(matches)}")
    return matches[0]


def stock_bmc(unit: str, block: list[str], directory: str, large_writes: bool) -> list[str]:
    name = f"{unit}-dpu-bmc"
    if not any(re.match(rf"^    power_target: {unit}-dpu\s*$", line) for line in block):
        fail(f"{name} is not the simulated BMC of {unit}-dpu")
    nics = [line for line in block if re.match(rf'^      - \{{network: [a-z0-9-]+, mac: "{MAC}"\}}\s*$', line)]
    if len(nics) != 1:
        fail(f"{name} must have exactly one NIC")
    mac = one(rf'mac: "{MAC}"', nics, f"{name} MAC")
    one(rf"rshim: \{{source: ({unit}-rshim), port: host,", block, f"{name} RShim attachment")
    network = one(rf"rshim: \{{source: {unit}-rshim, port: host,.* network: ([a-z0-9-]+)\}}", block,
                  f"{name} RShim network")
    depends = [line for line in block if line.startswith("    depends_on:")]
    tag = f"nico-local/bf3-rw-flash:{mac.replace(':', '-')}-{LARGE_FIFO_KIB if large_writes else 8}"
    return [
        f"  {name}:\n",
        "    # Stock BlueField-3 BMC firmware on vmctl's bluefield3-bmc board (stock-dpu-bmc-stack.py). Its writable\n",
        "    # flash carries this BMC's management MAC; the DPU's RShim is its USB RShim. No power_target.\n",
        "    board: {type: bluefield3-bmc, options: {fmc-model: mx66u51235f}}\n",
        f"    firmware: {directory}/firmware.mtd\n",
        f"    image: \"{tag}\"\n",
        "    devices:\n",
        f"      rshim: {{source: {unit}-rshim, port: host, network: {network}}}\n",
        f"      fru: {{source: {unit}-bluefield-fru, port: fru}}\n",
        f"      ipmb: {{source: {unit}-bluefield-fru, port: ipmb}}\n",
        "    nics:\n",
        *nics,
        "    allow_egress: false\n",
        *depends,
    ]


def version_parameters(versions: dict[str, str]) -> list[str]:
    """The FRU device's <component>_version parameters, in a fixed order, for the versions the BFB pin names."""
    for name, value in versions.items():
        if name not in VERSIONS:
            fail(f"unknown firmware version {name!r} ({', '.join(VERSIONS)})")
        if not PRINTABLE.fullmatch(value) or '"' in value or "\\" in value:
            fail(f"firmware version {name} must be printable ASCII without quotes or backslashes")
    return [f'      {name}_version: "{versions[name]}"\n' for name in VERSIONS if name in versions]


def system_image_guid(pf0: str) -> str:
    """The FRU device's system_image_guid, which the BMC reports as the version of its DPU_SYS_IMAGE firmware
    inventory entry. NICo reads the DPU's host-facing (PF0) MAC out of it: of the 16 hexadecimal digits it drops
    digits 7 to 10 and takes the rest as the MAC. A BlueField-3 has 0300 there."""
    digits = pf0.replace(":", "")
    return f"{digits[0:4]}:{digits[4:6]}03:00{digits[6:8]}:{digits[8:12]}"


def oob_mac(unit: str, dpu: list[str]) -> str:
    """The FRU device's oob_mac: the MAC of the DPU's own out-of-band interface, the DPU VM's NIC on the OOB network.
    The BMC reports it as the system's oob_net0 interface. NICo takes a DPU's OOB interface from there, ties the
    DPU's lease on that MAC to the DPU, and authorizes the DPU's agent by it."""
    return one(rf'^      - \{{network: [a-z0-9]+-oob, mac: "{MAC}"\}}', dpu, f"{unit}-dpu OOB NIC")


def port_macs(pf0: str) -> list[str]:
    """The FRU device's port0_mac and port1_mac: the DPU's two physical uplinks, which the BMC reports as its eth0 and
    eth1 FRUs. The mlx5 model reserves offsets 255 and 254 from the PF0 MAC for them."""
    base = int.from_bytes(bytes.fromhex(pf0.replace(":", "")), "big")
    return [f'      port{port}_mac: "{(base + offset).to_bytes(6, "big").hex(":")}"\n'
            for port, offset in enumerate((255, 254))]


def convert(source: str, units: list[str], directory: str, fru_build: str, large_writes: bool,
            versions: dict[str, str] | None = None, uplinks: bool = False, rshim_image: str = "",
            oob: bool = False) -> str:
    if not units:
        return source
    inventory = version_parameters(versions or {})
    for unit in units:
        if unit not in UNITS:
            fail(f"{unit} is not a DPF unit ({', '.join(UNITS)})")
    if len(set(units)) != len(units):
        fail("a unit is named twice")
    lines = source.splitlines(keepends=True)
    ranges = sections(lines)
    for section in ("devices", "vms"):
        if section not in ranges:
            fail(f"stack manifest has no {section} section")
    devices = entries(lines, *ranges["devices"])
    vms = entries(lines, *ranges["vms"])

    replacements: dict[int, tuple[int, list[str]]] = {}
    for unit in units:
        for needed in (f"{unit}-rshim", f"{unit}-mlx5"):
            if needed not in devices:
                fail(f"stack manifest has no device {needed}")
        for needed in (f"{unit}-dpu", f"{unit}-dpu-bmc"):
            if needed not in vms:
                fail(f"stack manifest has no VM {needed}")
        first, last = vms[f"{unit}-dpu-bmc"]
        bmc = lines[first:last]
        mac = one(rf'^      - \{{network: [a-z0-9-]+, mac: "{MAC}"\}}', bmc, f"{unit}-dpu-bmc MAC")
        replacements[first] = (last, stock_bmc(unit, bmc, directory, large_writes))

        first, last = devices[f"{unit}-rshim"]
        rshim = lines[first:last]
        if any(line.startswith("    parameters:") for line in rshim):
            fail(f"{unit}-rshim already has parameters")
        parameters = ["    parameters:\n", '      usb_only: "true"\n']
        if large_writes:
            parameters.append(f'      usb_boot_fifo_kib: "{LARGE_FIFO_KIB}"\n')
        dpu = lines[slice(*vms[f"{unit}-dpu"])]
        pf0 = one(rf'^      mac: "{MAC}"', lines[slice(*devices[f"{unit}-mlx5"])], f"{unit}-mlx5 MAC")
        serial = one(r"smbios: \{.*serial: ([A-Za-z0-9]+)\}", dpu, f"{unit}-dpu serial")
        fru = [
            f"  {unit}-bluefield-fru:\n",
            "    parameters:\n",
            f'      management_mac: "{mac}"\n',
            f'      pf0_mac: "{pf0}"\n',
            f'      serial_number: "{serial}"\n',
            f'      system_image_guid: "{system_image_guid(pf0)}"\n',
            *(port_macs(pf0) if uplinks else []),
            *([f'      oob_mac: "{oob_mac(unit, dpu)}"\n'] if oob else []),
            *inventory,
            f"    build: {fru_build}\n",
        ]
        source_lines = rshim[1:]
        if rshim_image:
            # A prebuilt device package instead of the vmctl-library build.
            if not any(line.startswith("    build:") for line in source_lines):
                fail(f"{unit}-rshim has no build to replace with the RShim image")
            source_lines = [f'    image: "{rshim_image}"\n' if line.startswith("    build:") else line
                            for line in source_lines]
        replacements[first] = (last, [rshim[0], *parameters, *source_lines, *fru])

    output: list[str] = []
    index = 0
    while index < len(lines):
        if index in replacements:
            last, block = replacements[index]
            output.extend(block)
            index = last
        else:
            output.append(lines[index])
            index += 1
    return "".join(output)


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument("stack", type=Path)
    parser.add_argument("--unit", action="append", default=[], help="a DPF unit to convert; repeat for more")
    parser.add_argument("--directory", required=True,
                        help="directory with firmware.mtd and one writable-flash image build per unit")
    parser.add_argument("--fru-build", required=True, help="source directory of the BlueField FRU device")
    parser.add_argument("--large-writes", action="store_true",
                        help=f"use the {LARGE_FIFO_KIB} KiB USB boot FIFO (needs the patched vendor RShim daemon)")
    parser.add_argument("--port-macs", action="store_true",
                        help="give the FRU device the DPU's uplink MACs (a vmctl-library whose device takes port0_mac)")
    parser.add_argument("--rshim-image", default="",
                        help="digest-pinned USB-capable RShim device package to use instead of the library build")
    parser.add_argument("--oob-mac", action="store_true",
                        help="give the FRU device the DPU's OOB interface MAC (a vmctl-library whose device takes oob_mac)")
    parser.add_argument("--version", action="append", default=[], metavar="COMPONENT=VALUE",
                        help=f"a firmware version of the stock BFB for the BMC's inventory ({', '.join(VERSIONS)}); "
                             "repeat for more")
    arguments = parser.parse_args()
    versions: dict[str, str] = {}
    for item in arguments.version:
        name, separator, value = item.partition("=")
        if not separator or name in versions:
            fail(f"--version wants COMPONENT=VALUE once for each component, got {item!r}")
        versions[name] = value
    if arguments.rshim_image and not re.fullmatch(r"[A-Za-z0-9_./:-]+@sha256:[0-9a-f]{64}", arguments.rshim_image):
        fail("--rshim-image wants a digest-pinned image reference (name@sha256:...)")
    for value in (arguments.directory, arguments.fru_build):
        if not re.fullmatch(r"[A-Za-z0-9_./-]+", value):
            fail(f"unsupported path {value!r}")
    sys.stdout.write(convert(arguments.stack.read_text(), arguments.unit, arguments.directory,
                             arguments.fru_build, arguments.large_writes, versions, arguments.port_macs,
                             arguments.rshim_image, arguments.oob_mac))


if __name__ == "__main__":
    main()
