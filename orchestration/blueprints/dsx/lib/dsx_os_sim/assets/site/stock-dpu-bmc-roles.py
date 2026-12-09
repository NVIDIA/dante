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
  - the FRU device is the vmctl-library's, built from the site's VM source;
  - the FRU device also reports the DPU's own OOB interface, by which NICo knows the DPU's lease and authorizes its
    agent;
  - the BMC keeps the start order of the BMC it replaces;
  - the unit's host BMC no longer serves the AC power cycle of the tray (iLO's AuxCycle): its settle time is
    removed. The host BMC answers that cycle on the assumption that something else cuts the DPU's power while the
    host is off, which the DPU BMC proxy's power follower does for the units behind the proxy. A stock unit is
    outside that follower; its own follower is installed in observe mode and changes nothing, and in enforce mode it
    still leaves a DPU alone that started less than its install grace ago. Answering the cycle there would report an
    AC power cycle that never reached the DPU. Without the settle time the host BMC rejects the cycle, as it did
    before it could serve one, and the failure is at the request that could not be carried out;
  - with --board-power the unit gets vmctl-library's board power controller instead, and its host BMC serves the
    cycle for real: the device's management port is on the host BMC, which is the only machine that sees it, and
    its other three ports hold the power of the host, the DPU and the DPU's BMC. The host BMC then cycles all three
    for iLO's AuxCycle and for a Redfish FullPowerCycle, and makes sure the DPU and its BMC are on before it
    starts or restarts the host (nico-local/bmc/run-bmc.sh, vm-bmc-mock --board-power). The unit keeps the power
    controller its host and DPU already share;
  - with --dpu-nvme-disk the unit's DPU has its disk on an NVMe controller. The real firmware streams a BFB to the
    DPU as it was served. A BFB that carries no bf.cfg, which is how NICo's own install arrives, selects its install
    target by itself: an NVMe disk when the board has one, otherwise an eMMC the virtual board does not have. DPF's
    bf.cfg names the target for either disk (dpf-bfcfg/make-bfcfg-suffix.py).

Units that are not named, and every other machine of a named unit apart from that one host BMC setting, keep their
entries. A manifest is read and written
as YAML, so its comments and layout are not kept.

The stock BMC has no power_target: vmctl has no path from that firmware to its DPU's power.

default-bfcfg gives the RShim device of each named stock unit the bf.cfg of a BFB that arrives with none, as the
device's default_config parameter. DPF's install carries DPF's bf.cfg, which holds the virtual-board suffix already
(site-config-bfcfg.py), and the device then ignores the default. NICo's native install (the BFB a decommission
installs) carries no bf.cfg: without a default the installer finds no disk and the installed OS has none of the
virtual board's settings. The default is what the DPU BMC proxy installs with for the units it fronts
(dpu-bmc-proxy/native.go): the native-install marker, then the suffix. The suffix holds the SSH keys of the site's
vmctl stacks, so it exists only after the stacks were started, which is after attach: this command runs then, and it
prints the role manifests it changed, one per line, for the deploy to apply (vm stack up). A unit that is not named,
and a unit the DPU BMC proxy fronts, is not read or written. The parameter is set only for a vmctl-library RShim
device whose source names it; with an older library, or an RShim device package, the manifests stay as they are.

  stock-dpu-bmc-roles.py attach --adapter DIR --state DIR --role-dir DIR --vmctl-source DIR --unit UNIT ...
  stock-dpu-bmc-roles.py default-bfcfg --role-dir DIR --vmctl-source DIR --suffix FILE --unit UNIT ...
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
# The RShim device parameter with the bf.cfg of a BFB that arrives with none. A vmctl-library RShim device may predate
# it; it is passed only to a device whose source names it.
DEFAULT_CONFIG = "default_config"
# The device refuses to start with a default_config over this size, or one that is not UTF-8 text free of control
# characters other than newline, carriage return and tab.
MAX_DEFAULT_CONFIG_BYTES = 1 << 20
# The first line of the virtual-board suffix (dpf-bfcfg/make-bfcfg-suffix.py).
SUFFIX_MARKER = "# dsx-site: the virtual board"
# What precedes the suffix in a bf.cfg without DPF's, as the DPU BMC proxy writes it for the units it fronts
# (dpu-bmc-proxy/native.go, nativeBFCfg): the suffix then skips the one step that needs DPF's cloud-init seed. Without
# it that step fails in a native install and the install hook stops before it sets the virtual UART.
NATIVE_INSTALL = "DSX_SITE_NATIVE_INSTALL=yes\n"
# The host BMC setting that makes it serve the tray's AC power cycle (nico-local/bmc/run-bmc.sh).
TRAY_POWER_SETTLE = "BMC_TRAY_POWER_SETTLE_SECONDS"
# vmctl's name for the NVMe controller of a disk attachment (volumes.<binding>.controller).
NVME = "nvme"
# The binding name of vmctl-library's board power controller on each of a unit's four machines, and the device's
# port for each: the host BMC manages the board, the other three are the machines whose power it holds.
BOARD_POWER_BINDING = "board_power_cycle"
BOARD_POWER_PORTS = (("{unit}-host-bmc", "management"), ("{unit}-host", "compute"), ("{unit}-dpu", "dpu"),
                     ("{unit}-dpu-bmc", "dpu_bmc"))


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
                rshim_image: str, fru_build: str, fru_parameters: set[str] | None, versions: dict[str, str],
                mctp_build: str | None = None, dpu_nvme_disk: bool = False,
                board_power_build: str = "") -> None:
    """Rewrite one unit's entries in its role stack. fru_build is the vmctl-library FRU device's build path, and
    fru_parameters names the optional parameters that device takes. dpu_nvme_disk puts the DPU's disk on NVMe.
    board_power_build, when set, is the build path of vmctl-library's board power controller, which the unit then
    gets."""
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
    if dpu_nvme_disk and "default" in (stack["vms"][dpu].get("volumes") or {}):
        fail(f"{dpu} already configures its disk")
    board = f"{unit}-board-power-cycle"
    if board_power_build:
        if board in devices:
            fail(f"the {unit} stack already has a device {board}")
        for name, _ in BOARD_POWER_PORTS:
            machine = stack["vms"].get(name.format(unit=unit))
            if not isinstance(machine, dict):
                fail(f"the {unit} stack has no VM {name.format(unit=unit)}")
            if BOARD_POWER_BINDING in (machine.get("devices") or {}):
                fail(f"{name.format(unit=unit)} already has a {BOARD_POWER_BINDING} device")
        if TRAY_POWER_SETTLE not in ((stack["vms"][f"{unit}-host-bmc"].get("env")) or {}):
            # The settle time is what marks the host BMC that answers the tray's power cycle today.
            fail(f"{unit}-host-bmc does not serve the tray's power cycle")

    config = {"firmware": str(firmware), "rshim_image": rshim_image or LIBRARY_RSHIM, "large_writes": large_writes}
    if mctp_build:
        # attach_unit validates package references. The site replaces this
        # placeholder with the local library build immediately below.
        config["mctp_image"] = "vmctl-library/bluefield-mctp@sha256:" + "0" * 64
    try:
        # Naming the device's source keeps the adapter from fetching vmctl-library: the site builds the device from
        # its own VM source.
        module.attach_unit(stack, state, config, bmc, dpu, nic, rshim, fru, unit, attachment["network"], versions,
                           fru_source=fru_build)
    except (KeyError, ValueError) as error:
        fail(f"{unit}: {error}")

    if mctp_build:
        mctp = stack["devices"][f"bluefield-mctp-{unit}"]
        mctp.pop("image")
        mctp["build"] = mctp_build

    if not rshim_image:
        stack["devices"][rshim] = {**library_rshim, "parameters": stack["devices"][rshim]["parameters"]}
    inventory = stack["devices"][fru]["parameters"]
    inventory["oob_mac"] = oob_mac(unit, stack["vms"][dpu])
    stack["devices"][fru]["build"] = fru_build
    for name in OPTIONAL_FRU_PARAMETERS:
        if name not in (fru_parameters or set()):
            inventory.pop(name, None)
    machine = stack["vms"][bmc]
    # The site imported the unit's writable flash under the tag attach_unit computed; it has no image build tooling.
    machine["image"] = machine["image"]["tag"]
    if "depends_on" in old:
        machine["depends_on"] = old["depends_on"]
    # Nothing cuts this unit's DPU while its host is off, so its host BMC must not answer the tray's AC power cycle.
    ((stack["vms"].get(f"{unit}-host-bmc") or {}).get("env") or {}).pop(TRAY_POWER_SETTLE, None)
    if dpu_nvme_disk:
        # vmctl's attachment of the disk the image supplies; its other volumes, if any, keep their controllers.
        stack["vms"][dpu]["volumes"] = {**(stack["vms"][dpu].get("volumes") or {}), "default": {"controller": NVME}}
    if board_power_build:
        # One device for the unit's board. The host BMC's attachment is the device's PCI function; the other three
        # give the device the power of their machines and are not visible in those guests. The device declares its
        # own power authority, so the attachments carry no lifecycle grants. The settle time is already gone: the
        # host BMC's launcher finds the device and serves the cycle with it.
        stack["devices"][board] = {"build": board_power_build}
        for name, port in BOARD_POWER_PORTS:
            machine = stack["vms"][name.format(unit=unit)]
            machine["devices"] = {**(machine.get("devices") or {}), BOARD_POWER_BINDING: {"source": board, "port": port}}


def attach(arguments: argparse.Namespace) -> None:
    versions = parse_versions(arguments.version, ("uefi", "bsp"))
    if arguments.rshim_image and not IMAGE.fullmatch(arguments.rshim_image):
        fail("--rshim-image wants a digest-pinned image reference (name@sha256:...)")
    units = check_units(arguments.unit)
    module = adapter(arguments.adapter)
    state = arguments.state.resolve()
    firmware = state / "stock-dpu-bmc/bf3-bmc-fw.fwpkg"
    library = arguments.vmctl_source / "devices/bluefield-fru"
    if not (library / "go.mod").is_file():
        fail(f"the vmctl-library at {arguments.vmctl_source} has no bluefield-fru device")
    source = (library / "main.go").read_text() if (library / "main.go").is_file() else ""
    fru_parameters = {name for name in OPTIONAL_FRU_PARAMETERS if name in source}
    fru_build = arguments.library_fru_build
    mctp_source = arguments.vmctl_source / "devices/bluefield-mctp"
    mctp_build = None
    if (mctp_source / "go.mod").is_file():
        mctp_build = str(Path(fru_build).parent / "bluefield-mctp")
    board_power_build = ""
    if arguments.board_power:
        if not (arguments.vmctl_source / "devices/board_power_controller/go.mod").is_file():
            fail(f"the vmctl-library at {arguments.vmctl_source} has no board_power_controller device")
        board_power_build = arguments.library_board_power_build
    stacks = {}
    for unit in units:
        manifest = arguments.role_dir / f"stack-{unit}.yaml"
        stack = read(manifest)
        attach_unit(module, stack, state, unit, firmware, arguments.large_writes, arguments.rshim_image, fru_build,
                    fru_parameters, versions, mctp_build, arguments.dpu_nvme_disk, board_power_build)
        stacks[manifest] = stack
    for manifest, stack in stacks.items():
        write(manifest, stack)


def check_default_config(text: str) -> None:
    """The RShim device's own rules for default_config, so a text it would refuse stops the deploy here and not a
    device that does not start."""
    size = len(text.encode("utf-8"))
    if size > MAX_DEFAULT_CONFIG_BYTES:
        fail(f"the default bf.cfg is {size} bytes, over {MAX_DEFAULT_CONFIG_BYTES}")
    for number, line in enumerate(text.split("\n"), 1):
        for char in line:
            if (ord(char) < 0x20 and char not in "\r\t") or ord(char) == 0x7F:
                fail(f"the default bf.cfg has the control character {ord(char):#04x} in line {number}")


def default_config(suffix: Path) -> str:
    """The bf.cfg of an install without DPF's: the native-install marker, then the virtual-board suffix as written."""
    try:
        # Bytes, not read_text: the text must reach the device as the proxy reads it, with its line ends unchanged.
        text = suffix.read_bytes().decode("utf-8")
    except OSError as error:
        fail(f"cannot read the virtual-board suffix {suffix}: {error.strerror}")
    except UnicodeDecodeError:
        fail(f"the virtual-board suffix {suffix} is not UTF-8")
    if not text.lstrip("\n").startswith(SUFFIX_MARKER):
        fail(f"{suffix} is not the virtual-board suffix: it does not start with {SUFFIX_MARKER!r}")
    text = NATIVE_INSTALL + text
    check_default_config(text)
    return text


def rshim_takes_default_config(vmctl_source: Path) -> bool:
    """Whether the vmctl-library RShim device of the site's VM source names the default_config parameter."""
    device = vmctl_source / "devices/rshim"
    return any(DEFAULT_CONFIG in path.read_text(errors="replace")
               for path in sorted(device.rglob("*.go")) if not path.name.endswith("_test.go"))


def set_default_config(stack: dict, unit: str, text: str | None) -> bool:
    """Set, or with no text remove, the default bf.cfg of one stock unit's RShim device in its role stack. Returns
    whether the stack changed."""
    rshim = f"{unit}-rshim"
    devices = stack.get("devices") or {}
    device = devices.get(rshim)
    parameters = device.get("parameters") if isinstance(device, dict) else None
    if f"{unit}-bluefield-fru" not in devices or not isinstance(parameters, dict) or parameters.get("usb_only") != "true":
        fail(f"{unit}-dpu-bmc is not on stock firmware: its RShim device takes no default bf.cfg")
    if "build" not in device:
        # An RShim device package (--rshim-image): its source is not here to say whether it takes the parameter.
        text = None
    before = parameters.get(DEFAULT_CONFIG)
    if text is None:
        parameters.pop(DEFAULT_CONFIG, None)
    else:
        parameters[DEFAULT_CONFIG] = text
    return parameters.get(DEFAULT_CONFIG) != before


def default_bfcfg(arguments: argparse.Namespace) -> None:
    units = check_units(arguments.unit)
    text = default_config(arguments.suffix)
    if not rshim_takes_default_config(arguments.vmctl_source):
        print(f"stock-dpu-bmc-roles: the RShim device of the vmctl-library at {arguments.vmctl_source} takes no "
              f"{DEFAULT_CONFIG}: a BFB without a bf.cfg is installed without the virtual board's settings",
              file=sys.stderr)
        text = None
    changed = {}
    for unit in units:
        manifest = arguments.role_dir / f"stack-{unit}.yaml"
        stack = read(manifest)
        if set_default_config(stack, unit, text):
            changed[manifest] = (unit, stack)
    for manifest, (unit, stack) in changed.items():
        write(manifest, stack)
        # The manifest is YAML: the device must get the text byte for byte.
        if read(manifest)["devices"][f"{unit}-rshim"]["parameters"].get(DEFAULT_CONFIG) != text:
            fail(f"the {DEFAULT_CONFIG} written to {manifest} does not read back as the default bf.cfg")
        print(manifest)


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
    command = commands.add_parser("attach")
    command.add_argument("--role-dir", required=True, type=Path, help="directory of the stack-<unit>.yaml files")
    command.add_argument("--unit", action="append", default=[], help="a DPF unit; repeat for more")
    command.add_argument("--version", action="append", default=[], metavar="COMPONENT=VALUE",
                         help=f"a firmware version of the stock BFB for the BMC's inventory "
                              f"({', '.join(VERSIONS)}); repeat for more")
    command.add_argument("--adapter", required=True, type=Path, help="directory with DANTE's stock_dpu_bmc.py")
    command.add_argument("--state", required=True, type=Path, help="the site's vm state directory")
    command.add_argument("--vmctl-source", required=True, type=Path,
                         help="the VM source the site's daemon was built from, with the vmctl-library devices")
    command.add_argument("--large-writes", action="store_true",
                         help="use the 128 KiB USB boot FIFO (needs the patched vendor RShim daemon)")
    command.add_argument("--dpu-nvme-disk", action="store_true",
                         help="attach each unit's DPU disk as NVMe instead of virtio")
    command.add_argument("--board-power", action="store_true",
                         help="give each unit vmctl-library's board power controller, managed by its host BMC")
    command.add_argument("--rshim-image", default="",
                         help="digest-pinned USB-capable RShim device package to use instead of the library build")
    command.add_argument("--library-fru-build", default="../../../dante-vm/devices/bluefield-fru",
                         help="the vmctl-library FRU device's build path as a role manifest names it")
    command.add_argument("--library-board-power-build", default="../../../dante-vm/devices/board_power_controller",
                         help="the vmctl-library board power controller's build path as a role manifest names it")
    command = commands.add_parser("default-bfcfg")
    command.add_argument("--role-dir", required=True, type=Path, help="directory of the stack-<unit>.yaml files")
    command.add_argument("--unit", action="append", default=[], help="a unit on stock firmware; repeat for more")
    command.add_argument("--vmctl-source", required=True, type=Path,
                         help="the VM source the site's daemon was built from, with the vmctl-library devices")
    command.add_argument("--suffix", required=True, type=Path,
                         help="the virtual-board bf.cfg suffix (dpf-bfcfg/make-bfcfg-suffix.py)")
    arguments = parser.parse_args()
    if arguments.command == "default-bfcfg":
        default_bfcfg(arguments)
        return
    for path in (arguments.library_fru_build, arguments.library_board_power_build):
        if not re.fullmatch(r"[A-Za-z0-9_./-]+", path):
            fail(f"unsupported path {path!r}")
    attach(arguments)


if __name__ == "__main__":
    main()
