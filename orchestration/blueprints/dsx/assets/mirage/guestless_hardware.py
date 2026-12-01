#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Project only the selected simulated DPU into an isolated stock hardware probe."""
import json
import os
from pathlib import Path
import re
import subprocess
import socket
import sys
import uuid
import tempfile

ROOT = Path("/var/lib/dsx/guestless-hardware")
MODEL = "BlueField-3 SmartNIC Main Card"
MAC = re.compile(r"(?:[0-9a-f]{2}:){5}[0-9a-f]{2}")


def project_worker_mode(identity):
    # This worker boots the modeled BF3's Arm OS. Only expose the mode
    # register for that worker's device. Other queries use the installed MFT.
    observed = json.loads((ROOT / "observed.json").read_bytes())
    if (not re.fullmatch(r"node-(?:[0-9a-f]{2}-){5}[0-9a-f]{2}-device-" +
                         identity["mac"].replace(":", "-"), socket.gethostname())
            or identity["kind"] != "bluefield-dpu" or identity["product_name"] != MODEL
            or observed["dmi_data"]["product_serial"] != identity["serial"]
            or observed["dpu_info"]["factory_mac_address"] != identity["host_pf_mac"]):
        raise ValueError("worker and observed BlueField identities differ")
    mode = ROOT / "internal_cpu_model"
    mode.write_text("EMBEDDED_CPU(1)\n")
    mst = Path("/dev/mst")
    mst.mkdir(exist_ok=True)
    device = mst / "mt41692_pciconf0"
    wrapper = Path("/usr/local/bin/mlxconfig")
    for link, target in ((device, mode), (wrapper, ROOT / "mlxconfig")):
        if os.path.lexists(link) and (not link.is_symlink() or link.readlink() != target):
            raise ValueError(f"foreign worker projection at {link}")
    tool = ROOT / "mlxconfig"
    tool.write_text("""#!/bin/sh
if [ "$#" = 4 ] && [ "$1" = -d ] && [ "$3" = q ] && [ "$4" = INTERNAL_CPU_MODEL ]; then
    # The stock NPD expands its MST glob before entering the worker mount namespace.
    device=$2
    if [ "$device" = '/dev/mst/mt*_pciconf0' ]; then
        set -- /dev/mst/mt*_pciconf0
        [ "$#" = 1 ] || exit 1
        device=$1
        set -- -d "$device" q INTERNAL_CPU_MODEL
    fi
    if [ "$device" = /dev/mst/mt41692_pciconf0 ]; then
        [ "$(readlink "$device")" = /var/lib/dsx/guestless-hardware/internal_cpu_model ] || exit 1
        mode=$(cat "$device") || exit 1
        printf 'INTERNAL_CPU_MODEL %s\\n' "$mode"
        exit
    fi
fi
exec /usr/bin/mlxconfig "$@"
""")
    tool.chmod(0o755)
    for link, target in ((device, mode), (wrapper, tool)):
        if not link.is_symlink():
            link.symlink_to(target)


def prepare(identity, firmware):
    serial = identity["serial"]
    if (identity["kind"] != "bluefield-dpu" or identity["product_name"] != MODEL
            or not re.fullmatch(r"[A-Za-z0-9._-]{1,80}", serial)
            or not all(MAC.fullmatch(identity[k]) for k in ["mac", "oob_mac", "host_pf_mac"])
            or not re.fullmatch(r"[0-9]+\.[0-9]+\.[0-9]+", firmware)):
        raise ValueError("invalid modeled BlueField identity")
    ROOT.mkdir(mode=0o700, parents=True, exist_ok=True)
    (ROOT / "empty").mkdir(exist_ok=True)
    (ROOT / "mst").mkdir(exist_ok=True)
    (ROOT / "mst/dsx_pciconf0").touch()
    mounts = []
    dmi = identity.get("dmi", {})
    vendor = dmi.get("system_vendor") or "Nvidia"
    # NICo's stock hardware_enumeration matches the BlueField DMI spelling
    # "Nvidia" case-sensitively before issuing the NIC firmware query.
    for key, value in {"sys_vendor": "Nvidia" if vendor.casefold() == "nvidia" else vendor, "product_name": MODEL, "product_serial": serial,
                       "board_name": "BlueField SoC", "board_version": "simulated",
                       "bios_date": "simulated", "bios_version": "simulated"}.items():
        (ROOT / key).write_text((dmi.get(key) or value) + "\n")
        mounts.append([key, "/sys/devices/virtual/dmi/id/" + key])
    for key in ("board_serial", "chassis_serial"):
        if key in dmi:
            (ROOT / key).write_text(dmi[key] + "\n")
            mounts.append([key, "/sys/devices/virtual/dmi/id/" + key])
    for directory in ["bus/pci/devices", "class/infiniband", "class/nvme", "class/block"]:
        if Path("/sys", directory).is_dir():
            mounts.append(["empty", "/sys/" + directory])
    part = identity.get("part_number") or "DSX-BF3"
    if not re.fullmatch(r"[A-Za-z0-9._-]{1,80}", part):
        raise ValueError("invalid DPU part number")
    query = (f"Description: {MODEL}\nFW Version: {firmware}\nFW Release Date: simulated\n"
             f"Part Number: {part}\nProduct Version: simulated\nBase MAC: {identity['host_pf_mac'].replace(':', '')}  1\n")
    (ROOT / "flint").write_text("#!/bin/sh\n[ \"$#\" = 4 ] && [ \"$1\" = -d ] && "
                                "[ \"$2\" = /dev/mst/dsx_pciconf0 ] && [ \"$3\" = q ] && [ \"$4\" = full ] || exit 2\n"
                                "cat <<'DSX_VPD'\n" + query + "DSX_VPD\n")
    (ROOT / "flint").chmod(0o755)
    mounts += [["mst", "/dev/mst"], ["flint", "/usr/local/bin/flint"]]
    # Enumerate only the modeled OOB NIC through libudev. Keep the Incus
    # management NIC and the hardware of the underlying Linux host out of inventory.
    nic = identity.get("interface", "dsxhw0")
    if nic not in ("prov0", "dsxhw0"):
        raise ValueError("unknown DPU discovery interface")
    links = json.loads(subprocess.check_output(["ip", "-j", "link"]))
    dev = next((link for link in links if link["ifname"] == nic), None)
    if dev is None and nic == "dsxhw0":
        subprocess.run(["ip", "link", "add", nic, "address", identity["oob_mac"], "type", "dummy"], check=True)
    dev, = json.loads(subprocess.check_output(["ip", "-j", "-d", "link", "show", nic]))
    if dev["address"] != identity["oob_mac"] or dev["linkinfo"]["info_kind"] != ("veth" if nic == "prov0" else "dummy"):
        raise ValueError("worker has a different modeled OOB device")
    db = ROOT / "udev/data"
    db.mkdir(parents=True, exist_ok=True)
    for old in db.glob("n[0-9]*"):
        old.unlink()
    (db / ("n"+str(dev["ifindex"]))).write_text(
        "I:1\nE:ID_PCI_SUBCLASS_FROM_DATABASE=Ethernet controller\n"
        "E:ID_VENDOR_FROM_DATABASE=Mellanox Technologies\nE:ID_MODEL_ID=0xa2dc\n"
        "E:ID_MODEL_FROM_DATABASE=" + MODEL + "\nE:ID_NET_NAME_MAC=enx" +
        identity["oob_mac"].replace(":", "") + "\n")
    view = ROOT / "netdev"
    (view / "device").mkdir(parents=True, exist_ok=True)
    (view / "device/numa_node").write_text("0\n")
    for attr in ("uevent", "address", "ifindex", "type", "iflink"):
        (view / attr).write_bytes((Path("/sys/class/net") / nic / attr).read_bytes())
    if not (view / "subsystem").is_symlink():
        (view / "subsystem").symlink_to("/sys/class/net")
    mounts.append(["netdev", "/sys/devices/virtual/net/" + nic])
    cpu = identity.get("cpu") or {}
    cores = int(cpu.get("cores_per_socket", len(os.sched_getaffinity(0))))
    sockets = int(cpu.get("sockets", 1))
    threads = int(cpu.get("threads_per_socket", cores))
    if min(cores, sockets, threads) <= 0 or threads % cores:
        raise ValueError("invalid modeled DPU CPU topology")
    cpuinfo = "".join(f"processor\t: {n}\nBogoMIPS\t: 0.00\nCPU implementer\t: 0x41\nCPU architecture: 8\n"
                      "CPU variant\t: 0x0\nCPU part\t: 0xd42\nCPU revision\t: 0\n\n" for n in range(sockets * threads))
    (ROOT / "cpuinfo").write_text(cpuinfo)
    vendor = cpu.get("vendor") or "ARM"
    model = cpu.get("model") or "Cortex-A78AE"
    if not all(v.isprintable() for v in (vendor, model)):
        raise ValueError("invalid modeled CPU description")
    (ROOT / "lscpu").write_text("#!/bin/sh\n[ \"$#\" = 0 ] || exit 2\ncat <<'DSX_CPU'\n"
                                f"Vendor ID: {vendor}\nModel name: {model}\nSocket(s): {sockets}\n"
                                f"Core(s) per socket: {cores}\nThread(s) per core: {threads // cores}\nDSX_CPU\n")
    (ROOT / "lscpu").chmod(0o755)
    mounts.append(["lscpu", "/usr/local/bin/lscpu"])
    mounts.append(["cpuinfo", "/host-cpu-info"])
    mounts.append(["udev", "/run/udev"])
    return mounts


def rack_identity(record):
    device = record["device"]
    dmi = device["dmi"]
    serial, = [entry["serial_number"] for entry in device["hardware_identity"] if entry["kind"] == "system"]
    interfaces = device["management_interfaces"]
    bmc, = [i for i in interfaces if i["kind"] == "bmc"]
    pf, = [i for i in interfaces if i["id"] == "host-pf"]
    boot, = [i for i in interfaces if i == record["boot_interface"]]
    if record["role"] != "dpu-os" or serial != dmi["product_serial"] or device["hardware"].get("gpus"):
        raise ValueError("expected the inventory-bound DPU OS with no attached GPUs")
    cpus = device["hardware"].get("cpus") or [{}]
    cpu, = cpus
    # The rack BMC uses the upstream wiwynn_gb200_nvl profile. Its B3240
    # Cold Aisle FRU is also what NICo reads during initial Redfish discovery.
    part = device.get("part_number") or "900-9D3B6-00CN-PA0"
    return {"kind": device["type"], "serial": serial, "part_number": part, "dmi": dmi, "product_name": dmi["product_name"],
            "cpu": cpu, "interface": "prov0", "mac": bmc["mac"], "host_pf_mac": pf["mac"], "oob_mac": boot["mac"]}


def prepare_rack(default_firmware):
    record = json.loads(Path("/etc/mirage/hardware.json").read_bytes())
    identity = rack_identity(record)
    if Path("/etc/mirage/system-serial").read_text().strip() != identity["serial"]:
        raise ValueError("DPU OS serial differs from the mounted equipment record")
    inventory = record["device"].get("firmware", {}).get("inventory", {})
    mounts = prepare(identity, inventory.get("DPU_NIC") or default_firmware)
    # Containerd can retry the init concurrently with a worker service restart.
    with tempfile.NamedTemporaryFile(mode="w", dir=ROOT, delete=False) as out:
        json.dump(mounts, out)
    os.replace(out.name, ROOT / "mounts.json")


def probe(identity, firmware, image):
    if not re.fullmatch(r"[\w.:/-]+@sha256:[0-9a-f]{64}", image):
        raise ValueError("stock DPU agent image digest required")
    mounts = prepare(identity, firmware)
    # Run the exact stock init command with a private data volume and the
    # worker's site CA. It has no client credentials or write access to Forge.
    with tempfile.TemporaryDirectory(dir=ROOT) as tmp:
        stage = Path(tmp)
        for directory in ("data", "forge"):
            (stage / directory).mkdir()
        cmd = ["ctr", "-n", "k8s.io", "run", "--rm", "--net-host", "--env", "SYSTEMD_DEVICE_VERIFY_SYSFS=0"]
        bind = [(ROOT / src, dst, "ro") for src, dst in mounts]
        bind.extend([("/sys", "/sys", "ro"), ("/etc/resolv.conf", "/host-resolv.conf", "ro"),
                     ("/proc/meminfo", "/host-mem-info", "ro"),
                     ("/var/lib/dsx/probe-site-ca.pem", "/var/run/secrets/nico-bootstrap-ca/ca.pem", "ro"),
                     (stage / "data", "/data", "rw"), (stage / "forge", "/opt/forge", "rw")])
        for source, target, access in sorted(bind, key=lambda entry: entry[1].count("/")):
            cmd.extend(["--mount", f"type=bind,src={source},dst={target},options=rbind:{access}"])
        cmd.extend([image, "dsx-inventory-"+uuid.uuid4().hex, "/opt/carbide/forge-dpu-agent",
                    "init-container", "--bootstrap-ca-source=mounted"])
        subprocess.run(cmd, check=True, timeout=140)
        info = json.loads((stage / "data/hw_output.json").read_bytes())
        if not (stage / "data/nameservers").read_text().strip():
            raise ValueError("stock init did not publish nameservers")
    if (info["dmi_data"]["product_serial"] != identity["serial"] or
            info["dpu_info"]["factory_mac_address"] != identity["host_pf_mac"] or
            info["dpu_info"]["firmware_version"] != firmware or info["gpus"]):
        raise ValueError("stock agent enumerated a different device")
    if [n["mac_address"] for n in info["network_interfaces"]] != [identity["oob_mac"]]:
        raise ValueError("stock agent did not discover its own OOB interface")
    (ROOT / "observed.json").write_text(json.dumps(info))
    (ROOT / "model.json").write_text(json.dumps({"identity": identity, "firmware": firmware}))
    (ROOT / "mounts.json").write_text(json.dumps(mounts))
    print("Stock agent enumerated", identity["serial"], identity["host_pf_mac"], firmware)


if __name__ == "__main__":
    if len(sys.argv) == 3 and sys.argv[1] == "prepare-rack":
        prepare_rack(sys.argv[2])
    elif sys.argv[1:] == ["restore"]:
        model = json.loads((ROOT / "model.json").read_bytes())
        mounts = prepare(model["identity"], model["firmware"])
        project_worker_mode(model["identity"])
        (ROOT / "mounts.json").write_text(json.dumps(mounts))
    else:
        probe(json.load(sys.stdin), sys.argv[1], sys.argv[2])
