#!/usr/bin/python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Prepare the inventory consumed by libudev inside the stock Scout unit."""
import ipaddress
import json
import os
from pathlib import Path
import re
import struct
import tempfile

ROOT = Path("/run/devlab-scout-hardware")
SYS = ROOT / "sys"
UDEV = ROOT / "udev/data"


def write(path, text):
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(text)


def attr(path, name, value):
    value = str(value)
    if "\n" in value or "\r" in value or "\x00" in value:
        raise ValueError(f"invalid inventory value for {name}")
    write(path / name, value + "\n")


def link(path, target):
    path.parent.mkdir(parents=True, exist_ok=True)
    path.symlink_to("/sys/" + str(target.relative_to(SYS)))


def device(path, subsystem, properties):
    write(path / "uevent", "".join(f"{k}={v}\n" for k, v in properties.items()))
    link(path / "subsystem", SYS / "class" / subsystem)
    link(SYS / "class" / subsystem / path.name, path)


def udev(key, props):
    if any("\n" in str(value) or "\r" in str(value) for value in props.values()):
        raise ValueError("invalid udev property")
    write(UDEV / key, "I:1\n" + "".join(f"E:{k}={v}\n" for k, v in props.items()))


def network(name, mac, *, attached_dpu=False):
    # Keep addresses and ifindices tied to the live Incus interfaces.
    real = Path("/sys/class/net", name)
    if real.joinpath("address").read_text().strip().lower() != mac.lower():
        raise ValueError(f"hardware MAC differs from the {name} interface")
    index = int(real.joinpath("ifindex").read_text())
    path = SYS / "devices/virtual/net" / name
    device(path, "net", {"INTERFACE": name, "IFINDEX": index})
    for field in ("address", "ifindex", "iflink", "type", "operstate", "mtu", "flags"):
        attr(path, field, real.joinpath(field).read_text().strip())
    attr(path / "device", "numa_node", 0)
    udev(f"n{index}", {"ID_PCI_SUBCLASS_FROM_DATABASE": "Ethernet controller",
                       "ID_VENDOR_FROM_DATABASE": "Mellanox Technologies",
                       "ID_MODEL_ID": "0xa2dc" if attached_dpu else "0x1021",
                       "ID_MODEL_FROM_DATABASE": "BlueField-3 host PF" if attached_dpu else "ConnectX",
                       "ID_NET_NAME_MAC": "enx" + mac.replace(":", "").lower()})


def host_interfaces(record, net):
    yield "tenant0", record["boot_interface"]["mac"], True
    # The second BlueField host PF is attached by the chassis provisioner.
    secondary = net / "tenant1/address"
    if secondary.is_file():
        yield "tenant1", secondary.read_text().strip(), True
    model = record["device"]
    for port in (model.get("physical_network") or {}).get("ports", []):
        source = port["source"]
        if source["type"] == "management_interface":
            continue
        name = port["name"]
        if not re.fullmatch(r"[a-z0-9][a-z0-9_-]{0,14}", name):
            raise ValueError("invalid inventory interface name")
        if source["type"] != "standalone":
            raise ValueError("unsupported host port source: " + source["type"])
        # The equipment also describes physical rails without an Incus NIC.
        # connectx_ipv4 explicitly requests the primary fabric attachment.
        required = name == "connectx0" and (model.get("metadata") or {}).get("devlab", {}).get("connectx_ipv4")
        if required or (net / name).exists():
            yield name, source["mac"], False


def storage(media):
    for i, item in enumerate(media):
        h = item["hardware"]
        pci = h["pci_path"]
        if item.get("kind") != "nvme" or not re.fullmatch(
                r"/devices/pci[0-9a-f]{4}:[0-9a-f]{2}(?:/[0-9a-f]{4}:[0-9a-f]{2}:[0-9a-f]{2}\.[0-7])+/nvme/nvme[0-9]+", pci):
            raise ValueError("unsupported modeled storage device")
        ctrl = SYS / pci.lstrip("/")
        pci_dev = ctrl.parent.parent
        write(pci_dev / "uevent", "PCI_SLOT_NAME=" + pci_dev.name + "\n")
        link(pci_dev / "subsystem", SYS / "bus/pci")
        link(SYS / "bus/pci/devices" / pci_dev.name, pci_dev)
        device(ctrl, "nvme", {"DEVNAME": ctrl.name})
        for field in ("model", "serial", "firmware_rev"):
            attr(ctrl, field, h.get(field, ""))
        ns = ctrl / (ctrl.name + "n1")
        # These numbers identify entries in the private udev database. No
        # block device is created or opened on the worker.
        devnum = f"259:{i}"
        device(ns, "block", {"MAJOR": 259, "MINOR": i, "DEVNAME": ns.name, "DEVTYPE": "disk"})
        attr(ns, "dev", devnum)
        attr(ns, "size", int(h["capacity_mib"]) * 2048)
        attr(ns, "removable", 0)
        link(SYS / "block" / ns.name, ns)
        link(SYS / "dev/block" / devnum, ns)
        udev("b" + devnum, {"ID_MODEL": h["model"], "ID_SERIAL_SHORT": h["serial"],
                            "ID_REVISION": h.get("firmware_rev", "unspecified")})


def site_names(endpoints, path):
    # The Incus management resolver does not serve the site's forge names.
    # Refresh only entries written for this guest's NICo provisioning network.
    marker = " # Devlab NICo service"
    current = path.read_text()
    retained = [line for line in current.splitlines() if not line.endswith(marker)]
    entries = [f"{ipaddress.IPv4Address(endpoints[key])} carbide-{key}.forge{marker}"
               for key in ("api", "pxe") if key in endpoints]
    updated = "\n".join([*entries, *retained, ""])
    if updated != current:
        with tempfile.NamedTemporaryFile("w", dir=path.parent, delete=False) as tmp:
            tmp.write(updated)
            os.fchmod(tmp.fileno(), path.stat().st_mode & 0o777)
        os.replace(tmp.name, path)


def prepare(record):
    model = record["device"]
    if record["role"] != "host-os" or model["hardware"].get("gpus"):
        raise ValueError("expected a Host OS inventory with zero GPUs")
    site_names(record.get("provisioning") or {}, Path("/etc/hosts"))
    # Scout gives its selected PXE MAC a higher-priority DHCP policy. Keep
    # the immutable equipment address and site routes on static host PFs.
    preferred = Path("/run/systemd/network/00-forge-scout-preferred.network.d/50-devlab-static.conf")
    if record["boot_interface"]["assignment"]["type"] == "static":
        source = Path("/etc/systemd/network/05-devlab-provision.network").read_text()
        _, section, settings = source.partition("[Network]\n")
        if not section or not settings.startswith("Address="):
            raise ValueError("missing static host PF address in Devlab provisioning network")
        write(preferred, "[Network]\nDHCP=no\n" + settings)
    else:
        preferred.unlink(missing_ok=True)
    # libudev discovers devices through class and bus indices, then resolves
    # their /sys/devices paths. Keep the cgroup and kernel mounts intact.
    for path in ("class/infiniband", "class/dmi", "class/net", "class/nvme", "class/block",
                 "devices", "bus/pci/devices", "block", "dev/block", "firmware"):
        (SYS / path).mkdir(parents=True, exist_ok=True)
    # Publish the firmware boot order that Stratum actually models. Stock
    # efivar probes a nonempty directory. A missing MOR variable then yields
    # its normal unsupported-variable result on a virtualized host.
    options = model.get("boot_options", [])
    if options and all(opt.get("method") == "uefi_http_v4" for opt in options):
        # Incus protects the physical efivarfs. Use efivar's supported legacy
        # sysfs layout in the private inventory tree for this modeled option.
        boot_order = SYS / "firmware/efi/vars/BootOrder-8be4df61-93ca-11d2-aa0d-00e098032b8c"
        boot_order.mkdir(parents=True, exist_ok=True)
        write(boot_order / "attributes", "EFI_VARIABLE_NON_VOLATILE\nEFI_VARIABLE_BOOTSERVICE_ACCESS\nEFI_VARIABLE_RUNTIME_ACCESS\n")
        (boot_order / "data").write_bytes(b"".join(struct.pack("<H", i) for i in range(len(options))))
    dmi = model.get("dmi") or {}
    serial, = [x["serial_number"] for x in model["hardware_identity"] if x["kind"] == "system"]
    if dmi.get("product_serial", serial) != serial:
        raise ValueError("inconsistent system identity")
    path = SYS / "devices/virtual/dmi/id"
    device(path, "dmi", {})
    for name, value in {"product_serial": serial, "product_name": model["type"], "sys_vendor": dmi.get("system_vendor", "NVIDIA"),
                        "board_name": model["type"], "board_serial": "", "chassis_serial": "",
                        "board_version": "", "bios_date": "", "bios_version": model.get("firmware", {}).get("inventory", {}).get("UEFI", "")}.items():
        attr(path, name, dmi.get(name, value))
    hardware = model["hardware"]
    cpu, = hardware["cpus"]
    sockets, cores, threads = (int(cpu[k]) for k in ("sockets", "cores_per_socket", "threads_per_socket"))
    if hardware["architecture"] != "aarch64" or min(sockets, cores, threads) <= 0 or threads % cores:
        raise ValueError("invalid ARM CPU topology")
    write(ROOT / "cpuinfo", "".join(f"processor\t: {n}\nBogoMIPS\t: 0.00\nCPU implementer\t: 0x41\n"
                                     "CPU architecture: 8\nCPU variant\t: 0x0\nCPU part\t: 0xd4f\n"
                                     "CPU revision\t: 0\n\n" for n in range(sockets * threads)))
    memory = hardware["memory"]
    size = sum(int(m["count"]) * int(m["size_mib"]) for m in memory)
    if size <= 0:
        raise ValueError("invalid host RAM inventory")
    # Incus already exposes its memory limit through lxcfs. Verify the
    # real reading Scout uses when SMBIOS has no hardware DIMM records.
    total = re.search(r"(?m)^MemTotal:\s+(\d+) kB$", Path("/proc/meminfo").read_text())
    if not total or int(total[1]) != size * 1024:
        raise ValueError("Incus memory limit differs from the modeled inventory")
    vendor, model_name = cpu.get("vendor") or "ARM", cpu.get("model") or "ARM"
    if not all(v.isprintable() for v in (vendor, model_name)):
        raise ValueError("invalid CPU description")
    write(ROOT / "lscpu-output", f"Vendor ID: {vendor}\nModel name: {model_name}\nSocket(s): {sockets}\n"
          f"Core(s) per socket: {cores}\nThread(s) per core: {threads // cores}\n")
    write(ROOT / "lscpu", "#!/bin/sh\n[ \"$#\" = 0 ] || exit 2\nexec cat /run/devlab-scout-hardware/lscpu-output\n")
    (ROOT / "lscpu").chmod(0o755)
    for name, mac, attached_dpu in host_interfaces(record, Path("/sys/class/net")):
        network(name, mac, attached_dpu=attached_dpu)
    storage(model.get("storage_media", []))


if __name__ == "__main__":
    prepare(json.loads(Path("/etc/devlab/hardware.json").read_bytes()))
