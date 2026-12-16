#!/usr/bin/python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Expose the bound DPU's switchdev ports and nonvolatile settings to DPF."""
import fcntl
import hashlib
import json
import os
from pathlib import Path
import re
import sys
import tempfile

RUNTIME = Path("/run/devlab-bluefield")
STATE = Path("/var/lib/devlab-bluefield")
PCI = Path("/sys/bus/pci/devices")
NET = Path("/sys/class/net")
BDF = re.compile(r"[0-9a-f]{4}:[0-9a-f]{2}:[01][0-9a-f]\.[0-7]")
# Defaults for the workshop BF3 firmware model. Only these registers are writable.
LIMITS = {
    "BOOT_DBG_LOG": 1, "PF_BAR2_ENABLE": 1, "PER_PF_NUM_SF": 1, "PF_TOTAL_SF": 512,
    "PF_SF_BAR_SIZE": 16, "NUM_PF_MSIX_VALID": 1, "PF_NUM_PF_MSIX_VALID": 1,
    "PF_NUM_PF_MSIX": 2048, "INTERNAL_CPU_MODEL": 1, "INTERNAL_CPU_OFFLOAD_ENGINE": 1,
    "SRIOV_EN": 1, "LAG_RESOURCE_ALLOCATION": 1, "NUM_OF_VFS": 250, "NUM_OF_PF": 2,
    "OFF_BOARD_SERIALIZER": 1,
}
for bus in ("00", "10", "12", "14", "16"):
    for field, maximum in (("HIERARCHY_TYPE", 2), ("SPEED", 5), ("WIDTH", 5)):
        LIMITS[f"PCI_BUS{bus}_{field}"] = maximum
DEFAULT = dict.fromkeys(LIMITS, "0")
DEFAULT.update(INTERNAL_CPU_MODEL="1", NUM_OF_PF="1", HIDE_PORT2_PF="False",
               LINK_TYPE_P1="ETH", LINK_TYPE_P2="ETH")


def atomic(path, value):
    with tempfile.NamedTemporaryFile(dir=path.parent, mode="w", delete=False) as out:
        json.dump(value, out, sort_keys=True)
        out.flush()
        os.fsync(out.fileno())
    os.replace(out.name, path)


def topology(record):
    dev = record["device"]
    if record["role"] != "dpu-os" or dev["type"] != "bluefield-dpu":
        raise ValueError("expected a bound BlueField DPU")
    model = dev["dmi"]["product_name"]
    device_id = next((v for k, v in (("BlueField-3", "0xa2dc"), ("BlueField-2", "0xa2d6"))
                      if k in model), None)
    if not device_id:
        raise ValueError("unknown BlueField generation: " + model)
    serial, = [i["serial_number"] for i in dev["hardware_identity"] if i["kind"] == "system"]
    switch = hashlib.sha256(serial.encode()).hexdigest()[:16]
    nics = dev["hardware"].get("nics") or [{}]
    if len(nics) > 2:
        raise ValueError("DPF supports at most two physical uplinks")
    ports = {}
    for index, nic in enumerate(nics):
        pci = nic.get("pci") or {}
        bdf = f"0000:03:00.{index}"
        if pci:
            addresses = [p for p in pci["path"].lower().split("/") if BDF.fullmatch(p)]
            if not addresses:
                raise ValueError("missing BDF in modeled NIC PCI path")
            bdf = addresses[-1]
        if bdf in ports:
            raise ValueError("duplicate physical function " + bdf)
        def ident(field, fallback):
            v = pci.get(field, "")
            return "0x" + v.lower().removeprefix("0x") if re.fullmatch(r"(?:0x)?[0-9a-fA-F]{4}", v) else fallback
        ports[bdf] = dict(port=f"p{index}", switch=switch, vendor=ident("vendor", "0x15b3"),
                          device=ident("device", device_id), numa_node=pci.get("numa_node", -1))
    return serial, ports


def prepare():
    serial, ports = topology(json.loads(Path("/etc/devlab/hardware.json").read_bytes()))
    # PCI VPD read-only resource with the SN keyword used by DPF's PF discovery.
    value = serial.encode("ascii")
    sn = b"SN" + len(value).to_bytes(1, "little") + value
    # Build in the worker's ordinary namespace, before systemd binds this view
    # read-only into the provisioning agent. Other services retain normal sysfs.
    for directory in ("pci", "net"):
        (RUNTIME / directory).mkdir(exist_ok=True)
    for link in NET.iterdir():
        if link.name not in [v["port"] for v in ports.values()]:
            target = RUNTIME / "net" / link.name
            if not target.is_symlink():
                target.symlink_to(link.resolve(strict=True))
    for bdf, spec in ports.items():
        port = spec["port"]
        live = (NET / port).resolve(strict=True)
        if live.parent != Path("/sys/devices/virtual/net"):
            raise ValueError("expected an Incus virtual uplink: " + port)
        device = RUNTIME / "pci" / bdf
        view = RUNTIME / "net" / port
        (device / "net").mkdir(parents=True, exist_ok=True)
        view.mkdir(exist_ok=True)
        for path, dest in ((device / "net" / port, NET / port), (view / "device", PCI / bdf)):
            if not path.is_symlink():
                path.symlink_to(dest)
        for attr in ("vendor", "device", "numa_node"):
            (device / attr).write_text(str(spec[attr]) + "\n")
        (device / "vpd").write_bytes(b"\x90" + len(sn).to_bytes(2, "little") + sn + b"\x78")
        for attr in live.iterdir():
            if attr.name not in ("device", "phys_port_name", "phys_switch_id") and not (view / attr.name).is_symlink():
                (view / attr.name).symlink_to(attr)
        # DPF enumerates vf* directories here. An Incus veth exposes zero VFs.
        if not (live / "smart_nic").exists():
            (view / "smart_nic").mkdir(exist_ok=True)
        (view / "phys_port_name").write_text(port + "\n")
        (view / "phys_switch_id").write_text(spec["switch"] + "\n")
    atomic(RUNTIME / "ports.json", ports)
    for bdf in ports:
        register(bdf, [], serial=serial)


def register(bdf, args, serial=None):
    if bdf not in json.loads((RUNTIME / "ports.json").read_bytes()):
        raise ValueError("unknown modeled device " + bdf)
    path = STATE / (bdf + ".json")
    with (STATE / (bdf + ".lock")).open("a") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX)
        if serial is not None:
            boot = Path("/proc/sys/kernel/random/boot_id").read_text().strip()
            state = json.loads(path.read_bytes()) if path.exists() else {
                "serial": serial, "default": DEFAULT, "next_boot": dict(DEFAULT), "boot": None}
            if state["serial"] != serial:
                raise ValueError("NVConfig state belongs to another DPU")
            if state["boot"] != boot:
                state.update(current=dict(state["next_boot"]), boot=boot)
                atomic(path, state)
            return
        state = json.loads(path.read_bytes())
        args = list(args)
        if args[:1] == ["-y"]:
            args.pop(0)
        reset = args[:1] == ["--with_default"]
        if reset:
            args.pop(0)
        if args[:1] in (["q"], ["query"]) and not reset:
            print("Configurations: Default Current Next Boot")
            for key in args[1:] or sorted(DEFAULT):
                print(key, *(state[s][key] for s in ("default", "current", "next_boot")))
            return
        if args == ["reset"] or reset:
            state["next_boot"] = dict(state["default"])
        if args[:1] == ["set"] and len(args) > 1:
            for pair in args[1:]:
                key, value = pair.split("=", 1)
                allowed = {"HIDE_PORT2_PF": ("True", "False"), "LINK_TYPE_P1": ("IB", "ETH"),
                           "LINK_TYPE_P2": ("IB", "ETH")}
                if key in LIMITS:
                    valid = bool(re.fullmatch(r"0|[1-9][0-9]*", value)) and int(value) <= LIMITS[key]
                else:
                    valid = value in allowed.get(key, ())
                if not valid:
                    raise ValueError("unsupported NVConfig setting " + pair)
                state["next_boot"][key] = value
        elif args != ["reset"] or reset:
            raise ValueError("unsupported mlxconfig operation")
        atomic(path, state)


def main(tool, args):
    if tool == "bluefield.py" and args == ["prepare"]:
        prepare()
    elif tool == "devlink" and args == ["port", "show", "-j"]:
        ports = json.loads((RUNTIME / "ports.json").read_bytes())
        print(json.dumps({"port": {f"pci/{bdf}/{p['port'][1:]}": {
            "type": "eth", "netdev": p["port"], "flavour": "physical", "port": int(p["port"][1:]),
            "switch_id": p["switch"]} for bdf, p in ports.items()}}))
    elif tool == "mlxconfig" and args[:1] == ["-d"] and len(args) >= 3:
        register(args[1], args[2:])
    else:
        raise ValueError("unsupported " + tool + " command")


if __name__ == "__main__":
    try:
        main(Path(sys.argv[0]).name, sys.argv[1:])
    except (OSError, ValueError, KeyError) as exc:
        sys.exit(str(exc))
