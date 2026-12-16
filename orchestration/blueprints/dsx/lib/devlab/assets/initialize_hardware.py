# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Install an immutable hardware view on a stopped Incus instance before first boot."""
import hashlib
import ipaddress
import json
import os
from pathlib import Path
import re
import subprocess
import tempfile
from uuid import UUID


def boot_network(role, nic, network):
    if not re.fullmatch(r"(?:[0-9a-fA-F]{2}:){5}[0-9a-fA-F]{2}", nic["mac"]):
        raise ValueError("invalid boot interface MAC")
    assignment = nic["assignment"]
    if role == "dpu-os":
        gateway = ipaddress.IPv4Interface(network["underlay"])
        requested = ipaddress.IPv4Address(assignment["requested_address"])
        if assignment["type"] != "dhcp" or requested not in gateway.network or requested in (
                gateway.ip, gateway.network.network_address, gateway.network.broadcast_address):
            raise ValueError("DPU boot interface needs a NICo lease on its underlay")
        interface = "prov0"
        lines = ["DHCP=ipv4", "[DHCPv4]", "ClientIdentifier=mac", "UseDNS=false", "UseRoutes=false"]
        vendor = assignment.get("vendor_class")
        if vendor:
            if not re.fullmatch(r"[a-zA-Z0-9:._-]{1,255}", vendor):
                raise ValueError("invalid DHCP vendor class")
            lines.append("VendorClassIdentifier=" + vendor)
        via = gateway.ip
    elif role == "host-os":
        if assignment["type"] == "dhcp":
            return None  # The existing tenant DHCP and routing units own dynamic PFs.
        if assignment["type"] != "static":
            raise ValueError("unsupported host boot PF assignment")
        address = ipaddress.IPv4Interface(f'{assignment["address"]}/{assignment["prefix"]}')
        interface = "tenant0"
        lines = ["Address=" + str(address)]
        via = ipaddress.IPv4Address(network["admin_gateway"])
    else:
        raise ValueError("invalid boot network role")
    for destination in dict.fromkeys((network["pxe"], network["api"])):
        lines.extend(("[Route]", "Destination=" + str(ipaddress.IPv4Address(destination)) + "/32",
                      "Gateway=" + str(via), "GatewayOnLink=yes"))
    return "\n".join(("[Match]", "Name=" + interface, "MACAddress=" + nic["mac"], "[Network]", *lines, ""))


def install_hardware(project, name, role, device, boot_nic=None, provisioning=None):
    """Expose the device record and its OS-visible DMI attributes without changing the Spark kernel."""
    if role not in ("host-os", "host-bmc", "dpu-os", "dpu-bmc", "nvlink-switch-tray", "power-shelf"):
        raise ValueError("invalid hardware role")
    cli = ["incus", "--project", project]
    candidates = json.loads(subprocess.check_output([*cli, "list", name, "--format=json", "--fast"]))
    instance, = [item for item in candidates if item["name"] == name]
    if instance["name"] != name or instance["type"] != "container":
        raise ValueError("cannot bind hardware to a different instance")
    uid = str(UUID(instance["config"]["volatile.uuid"]))
    view = {"role": role, "device": device}
    if boot_nic is not None:
        view["boot_interface"] = boot_nic
    if provisioning:
        view["provisioning"] = provisioning
    encoded = json.dumps(view, sort_keys=True, separators=(",", ":")).encode() + b"\n"
    digest = hashlib.sha256(encoded).hexdigest()
    # Per-instance storage; the parent is inaccessible to other host users.
    parent = Path("/var/lib/dsx/devlab-hardware")
    directory = parent / uid / digest
    files = {"hardware.json": encoded}
    targets = {"hardware.json": "/etc/devlab/hardware.json"}
    if provisioning:
        config = boot_network(role, boot_nic, provisioning)
        if config:
            files["boot.network"] = config.encode()
            targets["boot.network"] = "/etc/systemd/network/05-devlab-provision.network"
    if role in ("host-os", "dpu-os", "host-bmc", "dpu-bmc"):
        serials = {v["serial_number"] for v in device["hardware_identity"] if v["kind"] == "system"}
        if len(serials) != 1:
            raise ValueError("chassis hardware requires exactly one system serial")
        serial, = serials
        if not isinstance(serial, str) or not serial or len(serial) > 255 or any(ord(c) < 32 for c in serial):
            raise ValueError("invalid system serial")
        files["system-serial"] = (serial + "\n").encode()
        targets["system-serial"] = "/etc/devlab/system-serial"
    if role in ("host-os", "dpu-os"):
        dmi = dict(device.get("dmi") or {})
        if dmi.get("product_serial", serial) != serial:
            raise ValueError("DMI serial differs from system serial")
        # An omitted attribute is unavailable in the model. Mask the underlying
        # physical host values, including its chassis and board identifiers.
        for field in ("product_serial", "board_serial", "chassis_serial", "product_name", "board_name",
                      "sys_vendor", "board_version", "bios_version", "bios_date", "product_uuid"):
            value = serial if field == "product_serial" else dmi.get("system_vendor" if field == "sys_vendor" else field, "")
            if not isinstance(value, str) or len(value) > 255 or any(ord(c) < 32 for c in value):
                raise ValueError("invalid DMI attribute: " + field)
            files[field] = (value + "\n").encode()
            targets[field] = "/sys/devices/virtual/dmi/id/" + field
    bindings = {"devlab-" + field.replace(".", "-").replace("_", "-"):
                {"type": "disk", "source": str(directory / field), "path": path, "readonly": "true"}
                for field, path in targets.items()}
    devices = instance["devices"]
    kernel_config = Path("/boot/config-" + os.uname().release)
    if role == "dpu-os" and kernel_config.is_file() and (
            instance["status"] == "Stopped" or "devlab-kernel-config" in devices):
        bindings["devlab-kernel-config"] = {"type": "disk", "source": str(kernel_config),
                                            "path": str(kernel_config), "readonly": "true"}
    for key, desired in bindings.items():
        if key in devices and any(devices[key].get(k) != v for k, v in desired.items()):
            raise ValueError("instance already has different hardware: " + key)
    active = instance["status"] != "Stopped"
    if role in ("host-os", "dpu-os"):
        hardware = device.get("hardware") or {}
        limits = {}
        memory = hardware.get("memory") or []
        cpus = hardware.get("cpus") or []
        if memory and all(m.get("size_mib") and m.get("count") for m in memory):
            limits["limits.memory"] = str(sum(m["size_mib"] * m["count"] for m in memory)) + "MiB"
        if cpus and all(c.get("threads_per_socket") and c.get("sockets") for c in cpus):
            limits["limits.cpu"] = str(sum(c["threads_per_socket"] * c["sockets"] for c in cpus))
        changed = [key + "=" + value for key, value in limits.items() if instance["config"].get(key) != value]
        if changed:
            if active:
                raise ValueError("hardware resource limits differ on active instance " + name)
            subprocess.run([*cli, "config", "set", name, *changed], check=True)

    if active and (any(k not in devices for k in bindings) or
                   any(not (directory / k).is_file() or (directory / k).read_bytes() != v for k, v in files.items())):
        raise ValueError("hardware must be installed before starting " + name)
    parent.mkdir(mode=0o700, parents=True, exist_ok=True)
    if parent.is_symlink() or parent.stat().st_uid != 0 or parent.stat().st_mode & 0o077:
        raise ValueError("invalid hardware storage owner or permissions")
    directory.mkdir(mode=0o755, parents=True, exist_ok=True)
    for key, data in files.items():
        path = directory / key
        if path.exists():
            if path.read_bytes() != data:
                raise ValueError("retained hardware differs for " + name)
        else:
            with tempfile.NamedTemporaryFile(dir=directory, delete=False) as f:
                f.write(data)
            os.chmod(f.name, 0o444)
            os.replace(f.name, path)
    # Device additions are idempotent. A retry completes a partially prepared
    # stopped instance, and its boot is gated by the caller on this return.
    for key, spec in bindings.items():
        if key not in devices:
            subprocess.run([*cli, "config", "device", "add", name, key, "disk",
                            "source=" + spec["source"], "path=" + spec["path"], "readonly=true"], check=True,
                           stdout=subprocess.DEVNULL)
    return digest


def resolve_chassis(equipment, label):
    by_label = {d["label"]: d for d in equipment if d["enabled"]}
    host = by_label[label]
    boot, = host["boot_options"]
    label = boot["interface"]["equipment"]
    slot, = [a for a in host["attachments"] if a["kind"] == "pcie_card" and a["equipment"] == label]
    dpu = by_label[slot["equipment"]]
    if dpu["type"] != "bluefield-dpu" or host["container"] != dpu["container"]:
        raise ValueError("boot DPU and host must belong to the same rack")
    nic, = [i for i in dpu["management_interfaces"] if i["id"] == boot["interface"]["id"]]
    return host, dpu, nic
