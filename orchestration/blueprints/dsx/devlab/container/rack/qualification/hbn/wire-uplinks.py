# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Connect one software HBN's two uplinks through its Incus DPU to the rack switches."""
import argparse
import json
import re
import subprocess
from urllib.parse import quote


def run(*args, content=None):
    return subprocess.check_output(args, input=content, text=True, timeout=45).strip()


FORWARD = """#!/bin/sh
set -eu
for index in 0 1; do
    uplink=p$index
    hbn=hbn$index
    ip link set "$hbn" up
    test "$(ovs-vsctl port-to-br "$uplink")" = br-sfc
    ovs-vsctl --may-exist add-port br-sfc "$hbn"
    for port in "$uplink" "$hbn"; do
        ovs-vsctl --timeout=10 wait-until Interface "$port" 'ofport>0'
    done
    ovs-ofctl add-flow br-sfc "cookie=0x4d48554c,priority=100,in_port=$uplink,actions=output:$hbn"
    ovs-ofctl add-flow br-sfc "cookie=0x4d48554c,priority=100,in_port=$hbn,actions=output:$uplink"
done
"""


# The SFC controller owns br-sfc flows. Place each external HBN veth on a
# separate kernel bridge for the controller's corresponding patch interface.
SFC_LINKS = """#!/bin/sh
set -eu
for index in 0 1; do
    port=hbn$index
    bridge=br-hbn$index
    ip link set "$port" up
    ovs-vsctl --may-exist add-br "$bridge" -- set Bridge "$bridge" datapath_type=system fail_mode=standalone
    current=$(ovs-vsctl port-to-br "$port" 2>/dev/null || true)
    case "$current" in
        br-sfc) ovs-vsctl del-port br-sfc "$port" -- add-port "$bridge" "$port" ;;
        "") ovs-vsctl add-port "$bridge" "$port" ;;
        "$bridge") ;;
        *) echo "Unexpected bridge for $port: $current" >&2; exit 1 ;;
    esac
    ip link set "$bridge" up
done
"""


def wire(project, fleet, chassis, node, compose_project, switch_p0, switch_p1, managed_chain=False):
    if not re.fullmatch(r"[a-z0-9][a-z0-9-]{0,41}-hbn", compose_project):
        raise ValueError("invalid HBN Compose project")
    compose = compose_project
    switches = (switch_p0, switch_p1)
    cli = ["incus", "--project", project]
    instances = json.loads(run(*cli, "list", "-f", "json"))
    worker, = [obj for obj in instances if obj["config"].get("user.dsx.chassis") == chassis
               and obj["config"].get("user.dsx.fleet") == fleet and obj["config"].get("user.dsx.role") == "dpu-os"
               and obj["name"] == node]
    name = worker["name"]
    guest = [*cli, "exec", name, "--"]
    cables = []
    for side, switch in enumerate(switches):
        port = f"p{side}"
        physical = worker["expanded_devices"]["dsx-" + port]
        link = json.loads(run("incus", "query", "/1.0/networks/" + quote(physical["network"], safe="")
                              + "?project=" + quote(project, safe="")))
        if (physical["name"] != port or link["config"].get("user.dsx.fleet") != fleet
                or link["config"].get("user.dsx.role") != "devlab-link"
                or set(link["used_by"]) != {f"/1.0/instances/{host}?project={project}" for host in (name, switch)}):
            raise ValueError("unexpected equipment cabling for " + port)
        network, = json.loads(run("docker", "network", "inspect", compose + "_" + port))
        labels = network["Labels"]
        if (labels.get("com.docker.compose.project") != compose or labels.get("com.docker.compose.network") != port
                or network["Driver"] != "bridge" or not network["Internal"]
                or compose + "-hbn-1" not in {c["Name"] for c in network["Containers"].values()}):
            raise ValueError("unexpected HBN network for " + port)
        bridge = network.get("Options", {}).get("com.docker.network.bridge.name") or "br-" + network["Id"][:12]
        device = {"type": "nic", "nictype": "bridged", "parent": bridge, "name": f"hbn{side}"}
        key = "devlab-hbn-" + port
        previous = worker["expanded_devices"].get(key)
        if previous is not None and previous != device:
            raise ValueError("unexpected existing Incus device " + key)
        cables.append((key, device, previous))

    # Replace the standalone test peer with the actual rack peer on both links.
    peer, = json.loads(run("docker", "inspect", compose + "-peer-1"))
    labels = peer["Config"]["Labels"]
    if labels.get("com.docker.compose.project") != compose or labels.get("com.docker.compose.service") != "peer":
        raise ValueError("unexpected standalone HBN peer")
    for key, device, previous in cables:
        if previous is None:
            run(*cli, "config", "device", "add", name, key, "nic",
                *[f"{k}={v}" for k, v in device.items() if k != "type"])
    # Install the paired forwarding rules again after ovs-vswitchd recreates its datapath.
    run(*guest, "install", "-d", "/etc/systemd/system/openvswitch-switch.service.d")
    run(*guest, "tee", "/usr/local/sbin/devlab-hbn-uplinks", content=SFC_LINKS if managed_chain else FORWARD)
    run(*guest, "chmod", "0755", "/usr/local/sbin/devlab-hbn-uplinks")
    run(*guest, "tee", "/etc/systemd/system/openvswitch-switch.service.d/devlab-hbn.conf",
        content="[Service]\nExecStartPost=/usr/local/sbin/devlab-hbn-uplinks\n")
    run(*guest, "systemctl", "daemon-reload")
    run(*guest, "/usr/local/sbin/devlab-hbn-uplinks")
    if peer["State"]["Running"]:
        run("docker", "stop", compose + "-peer-1")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    for arg in ("project", "fleet", "chassis", "node", "compose-project", "switch-p0", "switch-p1"):
        parser.add_argument("--" + arg, required=True)
    parser.add_argument("--managed-chain", action="store_true", help="Use the DPF uplink-chain.yaml profile")
    wire(**vars(parser.parse_args()))
