#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Put the chosen DPF units' DPU BMCs on stock BlueField-3 BMC firmware in their role manifests.

The attach itself is DANTE's stock_dpu_bmc.py (attach_unit, the nico-local-dpf stack's adapter, staged under
dante/stock-dpu-bmc): the simulated BMC guest becomes vmctl's bluefield3-bmc board booting the vendor flash, the
unit's RShim device becomes the BMC's USB RShim, and a BlueField FRU device answers the firmware's I2C and IPMB
inventory. This script gives it each unit's role manifest (<role-dir>/stack-<unit>.yaml, after the site manifest was
split) and then sets what the site does differently from the lab:

  - the writable flash is an image the site imported, named by its tag, not an image build;
  - the RShim device stays the vmctl-library build unless --rshim-image names a package;
  - the FRU device is DANTE's embedded copy, built against the site's vmctl source, or the vmctl-library's;
  - the FRU device also reports the DPU's own OOB interface, by which NICo knows the DPU's lease and authorizes its
    agent;
  - the BMC keeps the start order of the BMC it replaces.

Units that are not named, and every other machine of a named unit, keep their entries. A manifest is read and written
as YAML, so its comments and layout are not kept.

The stock BMC has no power_target: vmctl has no path from that firmware to its DPU's power.

  stock-dpu-bmc-roles.py attach --adapter DIR --state DIR --role-dir DIR --vmctl-source DIR --unit UNIT ...
  stock-dpu-bmc-roles.py inventory --role-dir DIR --unit UNIT --version uefi=... --version bsp=... [--oob-mac]
"""

from __future__ import annotations

import argparse
import importlib.util
import os
import re
import sys
import types
from pathlib import Path

UNITS = ("dhs", "dh", "dh2", "dh3")
# The firmware inventory the FRU device's fw_info record reports, and the stock BFB pin key each value comes from.
VERSIONS = ("uefi", "bsp", "atf", "os", "ofed", "nic")
PRINTABLE = re.compile(r"[ -~]+")
MAC = re.compile(r"[0-9a-f]{2}(?::[0-9a-f]{2}){5}")
IMAGE = re.compile(r"[A-Za-z0-9_./:-]+@sha256:[0-9a-f]{64}")
# attach_unit wants a package reference for the RShim device. The site's default is the vmctl-library build, which
# this stands in for until the device entry gets its build back.
LIBRARY_RSHIM = "vmctl-library/rshim@sha256:" + "0" * 64
# Parameters a vmctl-library FRU device may predate; they are passed only to a device whose source names them.
OPTIONAL_FRU_PARAMETERS = ("port0_mac", "port1_mac", "oob_mac")


def fail(message: str) -> None:
    raise SystemExit(f"stock-dpu-bmc-roles: {message}")


def yaml_module() -> types.ModuleType:
    try:
        import yaml
    except ImportError:
        fail("PyYAML is not installed (python3-yaml)")
    return yaml


def adapter(directory: Path) -> types.ModuleType:
    """DANTE's stock_dpu_bmc.py."""
    path = directory / "stock_dpu_bmc.py"
    if not path.is_file():
        fail(f"{path} is missing")
    yaml_module()
    spec = importlib.util.spec_from_file_location("stock_dpu_bmc", path)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


def read(manifest: Path) -> dict:
    if not manifest.is_file() or manifest.is_symlink():
        fail(f"no role manifest {manifest}")
    stack = yaml_module().safe_load(manifest.read_text())
    if not isinstance(stack, dict) or not isinstance(stack.get("vms"), dict):
        fail(f"{manifest} is not a stack manifest")
    return stack


def write(manifest: Path, stack: dict) -> None:
    pending = manifest.with_name(manifest.name + ".pending")
    pending.write_text(yaml_module().safe_dump(stack, sort_keys=False, width=120))
    os.replace(pending, manifest)


def check_versions(versions: dict[str, str], required: tuple[str, ...]) -> None:
    for name, value in versions.items():
        if name not in VERSIONS:
            fail(f"unknown firmware version {name!r} ({', '.join(VERSIONS)})")
        if not PRINTABLE.fullmatch(value) or '"' in value or "\\" in value:
            fail(f"firmware version {name} must be printable ASCII without quotes or backslashes")
    for name in required:
        if name not in versions:
            fail(f"the {name} version is required")


def oob_mac(unit: str, dpu: dict) -> str:
    """The MAC of the DPU's own out-of-band interface: the DPU VM's NIC that the manifest names as DPU_OOB_MAC. The
    BMC reports it as the system's OOB interface; NICo ties the DPU's lease on that MAC to the DPU."""
    value = ((dpu.get("env") or {}).get("DPU_OOB_MAC") or {}).get("value")
    if not isinstance(value, str) or not MAC.fullmatch(value):
        fail(f"{unit}-dpu names no DPU_OOB_MAC")
    if value not in [nic.get("mac") for nic in dpu.get("nics") or []]:
        fail(f"{unit}-dpu has no NIC with its DPU_OOB_MAC {value}")
    return value


def attach_unit(module: types.ModuleType, stack: dict, state: Path, unit: str, firmware: Path, large_writes: bool,
                rshim_image: str, fru_build: str, fru_parameters: set[str] | None, versions: dict[str, str]) -> None:
    """Rewrite one unit's entries in its role stack. fru_build replaces the embedded FRU device's build path when
    set, and fru_parameters then names the optional parameters that device takes."""
    bmc, dpu, nic, rshim, fru = (f"{unit}-dpu-bmc", f"{unit}-dpu", f"{unit}-mlx5", f"{unit}-rshim",
                                 f"{unit}-bluefield-fru")
    devices = stack.get("devices") or {}
    for needed in (rshim, nic):
        if needed not in devices:
            fail(f"the {unit} stack has no device {needed}")
    for needed in (dpu, bmc):
        if needed not in stack["vms"]:
            fail(f"the {unit} stack has no VM {needed}")
    if fru in devices:
        fail(f"{bmc} is already on stock firmware")
    old = stack["vms"][bmc]
    if old.get("power_target") != dpu:
        fail(f"{bmc} is not the simulated BMC of {dpu}")
    if len(old.get("nics") or []) != 1:
        fail(f"{bmc} must have exactly one NIC")
    attachment = (old.get("devices") or {}).get("rshim") or {}
    if attachment.get("source") != rshim or attachment.get("port") != "host" or not attachment.get("network"):
        fail(f"{bmc} does not hold the host side of {rshim} on a network")
    library_rshim = dict(devices[rshim])
    if "parameters" in library_rshim:
        fail(f"{rshim} already has parameters")
    if not rshim_image and "build" not in library_rshim:
        fail(f"{rshim} has no vmctl-library build")

    config = {"firmware": str(firmware), "rshim_image": rshim_image or LIBRARY_RSHIM, "large_writes": large_writes}
    try:
        module.attach_unit(stack, state, config, bmc, dpu, nic, rshim, fru, unit, attachment["network"], versions)
    except (KeyError, ValueError) as error:
        fail(f"{unit}: {error}")

    if not rshim_image:
        stack["devices"][rshim] = {**library_rshim, "parameters": stack["devices"][rshim]["parameters"]}
    inventory = stack["devices"][fru]["parameters"]
    inventory["oob_mac"] = oob_mac(unit, stack["vms"][dpu])
    if fru_build:
        stack["devices"][fru]["build"] = fru_build
        for name in OPTIONAL_FRU_PARAMETERS:
            if name not in (fru_parameters or set()):
                inventory.pop(name, None)
    machine = stack["vms"][bmc]
    # The site imported the unit's writable flash under the tag attach_unit computed; it has no image build tooling.
    machine["image"] = machine["image"]["tag"]
    if "depends_on" in old:
        machine["depends_on"] = old["depends_on"]


def attach(arguments: argparse.Namespace) -> None:
    versions = parse_versions(arguments.version, ("uefi", "bsp"))
    if arguments.rshim_image and not IMAGE.fullmatch(arguments.rshim_image):
        fail("--rshim-image wants a digest-pinned image reference (name@sha256:...)")
    units = check_units(arguments.unit)
    module = adapter(arguments.adapter)
    state = arguments.state.resolve()
    firmware = state / "stock-dpu-bmc/bf3-bmc-fw.fwpkg"
    fru_build, fru_parameters = "", None
    if arguments.fru_device == "library":
        library = arguments.vmctl_source / "devices/bluefield-fru"
        if not (library / "go.mod").is_file():
            fail(f"the vmctl-library at {arguments.vmctl_source} has no bluefield-fru device")
        source = (library / "main.go").read_text() if (library / "main.go").is_file() else ""
        fru_parameters = {name for name in OPTIONAL_FRU_PARAMETERS if name in source}
        fru_build = arguments.library_fru_build
    stacks = {}
    for unit in units:
        manifest = arguments.role_dir / f"stack-{unit}.yaml"
        stack = read(manifest)
        attach_unit(module, stack, state, unit, firmware, arguments.large_writes, arguments.rshim_image, fru_build,
                    fru_parameters, versions)
        stacks[manifest] = stack
    if not fru_build:
        # attach_unit copied the embedded device; it builds against the same SDK as the site's VM daemon.
        go_mod = state / "stock-dpu-bmc/bluefield-fru/go.mod"
        with go_mod.open("a") as output:
            output.write(f'\nreplace github.com/NVIDIA/vmctl => "{arguments.vmctl_source.resolve()}"\n')
    for manifest, stack in stacks.items():
        write(manifest, stack)


def update_inventory(arguments: argparse.Namespace) -> None:
    """Bring an attached unit's FRU inventory in line: the named versions, and with oob_mac the DPU's OOB interface
    where a manifest written before the device reported it lacks one."""
    versions = parse_versions(arguments.version, ())
    for unit in check_units(arguments.unit):
        manifest = arguments.role_dir / f"stack-{unit}.yaml"
        stack = read(manifest)
        device = (stack.get("devices") or {}).get(f"{unit}-bluefield-fru")
        if not isinstance(device, dict) or not isinstance(device.get("parameters"), dict):
            fail(f"{manifest} has no {unit}-bluefield-fru device: {unit} is not on stock firmware")
        device["parameters"].update({f"{name}_version": value for name, value in versions.items()})
        if arguments.oob_mac:
            device["parameters"]["oob_mac"] = oob_mac(unit, stack["vms"].get(f"{unit}-dpu") or {})
        write(manifest, stack)


def check_units(units: list[str]) -> list[str]:
    if not units:
        fail("no unit named")
    for unit in units:
        if unit not in UNITS:
            fail(f"{unit} is not a DPF unit ({', '.join(UNITS)})")
    if len(set(units)) != len(units):
        fail("a unit is named twice")
    return units


def parse_versions(items: list[str], required: tuple[str, ...]) -> dict[str, str]:
    versions: dict[str, str] = {}
    for item in items:
        name, separator, value = item.partition("=")
        if not separator or name in versions:
            fail(f"--version wants COMPONENT=VALUE once for each component, got {item!r}")
        versions[name] = value
    check_versions(versions, required)
    return versions


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    commands = parser.add_subparsers(dest="command", required=True)
    for name in ("attach", "inventory"):
        command = commands.add_parser(name)
        command.add_argument("--role-dir", required=True, type=Path, help="directory of the stack-<unit>.yaml files")
        command.add_argument("--unit", action="append", default=[], help="a DPF unit; repeat for more")
        command.add_argument("--version", action="append", default=[], metavar="COMPONENT=VALUE",
                             help=f"a firmware version of the stock BFB for the BMC's inventory "
                                  f"({', '.join(VERSIONS)}); repeat for more")
    commands.choices["inventory"].add_argument("--oob-mac", action="store_true",
                                               help="also report the DPU's OOB interface MAC")
    command = commands.choices["attach"]
    command.add_argument("--adapter", required=True, type=Path, help="directory with DANTE's stock_dpu_bmc.py")
    command.add_argument("--state", required=True, type=Path, help="the site's vm state directory")
    command.add_argument("--vmctl-source", required=True, type=Path,
                         help="the VM source the site's daemon was built from, with the vmctl-library devices")
    command.add_argument("--large-writes", action="store_true",
                         help="use the 128 KiB USB boot FIFO (needs the patched vendor RShim daemon)")
    command.add_argument("--rshim-image", default="",
                         help="digest-pinned USB-capable RShim device package to use instead of the library build")
    command.add_argument("--fru-device", choices=("embedded", "library"), default="embedded",
                         help="the FRU device: DANTE's embedded copy or the vmctl-library's")
    command.add_argument("--library-fru-build", default="../../../dante-vm/devices/bluefield-fru",
                         help="the vmctl-library FRU device's build path as a role manifest names it")
    arguments = parser.parse_args()
    if arguments.command == "attach":
        if not re.fullmatch(r"[A-Za-z0-9_./-]+", arguments.library_fru_build):
            fail(f"unsupported path {arguments.library_fru_build!r}")
        attach(arguments)
    else:
        update_inventory(arguments)


if __name__ == "__main__":
    main()
