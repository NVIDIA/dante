#!/usr/bin/python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Start DPF with the provision link assigned to this BlueField by NICo."""
import json
import os
from pathlib import Path
import subprocess
import tempfile

import yaml


def software_ovs(script):
    """Adapt the GB200 BFB script to the kernel datapath and Incus uplink."""
    omit = {
        "ovs-appctl --timeout 15 dpctl/del-dp system@ovs-system || true",
        *("_ovs-vsctl set Open_vSwitch . other_config:" + setting for setting in
          ("doca-init=true", "dpdk-max-memzones=50000", "hw-offload=true", "pmd-quiet-idle=true")),
    }
    changes = {
        "_ovs-vsctl set bridge br-sfc datapath_type=netdev": "_ovs-vsctl set bridge br-sfc datapath_type=system",
        "_ovs-vsctl set bridge br-hbn datapath_type=netdev": "_ovs-vsctl set bridge br-hbn datapath_type=system",
        "_ovs-vsctl --may-exist add-port br-sfc p0 -- set Interface p0 type=dpdk mtu_request=9216":
            "_ovs-vsctl --may-exist add-port br-sfc p0 -- set Interface p0 type=system mtu_request=9216",
    }
    lines = script.splitlines()
    if any(lines.count(line) != 1 for line in omit | changes.keys()):
        raise ValueError("GB200 OVS hardware configuration differs from the supported BFB profile")
    body = [changes.get(line, line) for line in lines if line not in omit]
    return "\n".join(["#!/bin/bash", "set -e", *body,
                      # Earlier guestless OVS databases can retain br-sfc
                      # without its local port. Restore only that missing row.
                      "if [ -z \"$(ovs-vsctl --if-exists get Port br-sfc name)\" ]; then",
                      "  ovs-vsctl -- --id=@i create Interface name=br-sfc type=internal"
                      " -- --id=@p create Port name=br-sfc interfaces=@i -- add Bridge br-sfc ports @p",
                      "fi",
                      # Mirage attaches the Incus host-facing port to this bridge.
                      "ovs-vsctl --may-exist add-br br-vpc -- set Bridge br-vpc datapath_type=system",
                      "ip link set dev br-vpc up",
                      "ip link set dev br-sfc up",
                      "test \"$(ovs-vsctl port-to-br p0)\" = br-sfc",
                      "test \"$(ovs-vsctl get Interface p0 ofport)\" -gt 0",
                      "test \"$(ovs-vsctl get Interface p0 error)\" = '[]'",
                      "ovs-appctl dpif/show | grep -q '^system@ovs-system:'", ""])


def container_flavor(args, source, target):
    original = "--dpuflavor=" + str(source)
    if [a for a in args if a.startswith("--dpuflavor")] != [original]:
        raise ValueError("expected the bound BFB flavor argument")
    flavor = yaml.safe_load(source.read_bytes())
    if flavor["kind"] != "DPUFlavor" or not flavor["metadata"].get("uid"):
        raise ValueError("expected the verified DPF flavor")
    grub = flavor["spec"].get("grub") or {}
    # These are bootloader options on the GB200 profile. Retain unknown
    # options so the stock agent still checks future flavor requirements.
    bare_metal = {"console", "earlycon", "fixrttc", "net.ifnames", "biosdevname",
                  "iommu.passthrough", "cgroup_no_v1", "hugepagesz", "hugepages", "default_hugepagesz"}
    if "kernelParameters" in grub:
        grub["kernelParameters"] = [v for v in grub["kernelParameters"] if v.split("=", 1)[0] not in bare_metal]
    print("Using local Incus flavor derived from", flavor["metadata"]["name"], flavor["metadata"]["uid"], flush=True)
    flavor["metadata"] = {"name": "mirage-incus-" + flavor["metadata"]["name"]}
    with tempfile.NamedTemporaryFile(mode="w", dir=target.parent, delete=False) as out:
        yaml.safe_dump(flavor, out)
    os.replace(out.name, target)
    return ["--dpuflavor=" + str(target) if a == original else a for a in args]


def main():
    record = json.loads(Path("/etc/mirage/hardware.json").read_bytes())
    device = record["device"]
    if record["role"] != "dpu-os" or device["type"] != "bluefield-dpu":
        raise ValueError("expected a BlueField DPU OS")
    port, = [p for p in device["management_interfaces"] if p == record["boot_interface"]]
    link, = json.loads(subprocess.check_output(["ip", "-j", "-4", "address", "show", "dev", "prov0"]))
    lease = Path("/run/systemd/netif/leases", str(link["ifindex"])).read_text().splitlines()
    address = port["assignment"]["requested_address"]
    if (port["assignment"]["type"] != "dhcp" or Path("/sys/class/net/prov0/address").read_text().strip() != port["mac"].lower()
            or "ADDRESS=" + address not in lease or not any(a["local"] == address for a in link["addr_info"])):
        raise ValueError("waiting for the bound DPU provision lease")
    args = Path("/opt/dpf/dpuagent.conf").read_text().splitlines()
    source = Path("/opt/dpf/dpuflavor.yaml")
    args = container_flavor(args, source, Path("/run/mirage-bluefield/incus-flavor.yaml"))
    # BFB cloud-init renders this path from rawConfigScript. The verified
    # local flavor carries the same field even when cloud-init did not run.
    script = (yaml.safe_load(source.read_bytes())["spec"].get("ovs") or {}).get("rawConfigScript")
    if script and script.strip():
        content = software_ovs(script)
        with tempfile.NamedTemporaryFile(mode="w", dir=source.parent, delete=False) as out:
            out.write(content)
            os.fchmod(out.fileno(), 0o700)
        os.replace(out.name, source.with_name("ovs.sh"))
    binary = "/opt/dpf/dpuagent"
    os.execv(binary, [binary, *args, "--skip-network-config", "--skip-dns-config", "--skip-sysctl",
                      "--skip-kernel-cmd-line", "--skip-containerd-config", "--skip-remove-builtin-kubelet",
                      "--skip-configure-kubelet", "--skip-start-kubelet", "--skip-sf-config"])


if __name__ == "__main__":
    main()
