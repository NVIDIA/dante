#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Start stock DHCP and FMDS for one explicitly selected Mirage DPU."""
import argparse
import hashlib
import ipaddress
import json
import os
from pathlib import Path
import re
import subprocess


def run(*args, input=None):
    return subprocess.run(args, input=input, text=True, stdout=subprocess.PIPE, check=True).stdout.strip()


def deploy(args):
    project = args.project
    node = args.node
    incus = ["incus", "--project", project]
    worker = [*incus, "exec", node, "--"]
    record = json.loads(run(*incus, "list", node, "-f", "json"))
    instance, = (item for item in record if item["name"] == node)
    config = instance["expanded_config"]
    if (instance["status"] != "Running" or config.get("user.dsx.role") != "dpu-os" or
            config.get("user.dsx.fleet") != args.fleet or config.get("user.dsx.chassis") != args.chassis):
        raise ValueError("selected instance does not match the requested running DPU")
    networks = json.loads(run(*worker, "ip", "-j", "-4", "address", "show", "dev", "cni0"))
    cni, = networks[0]["addr_info"]
    pod_network = ipaddress.IPv4Network((cni["local"], cni["prefixlen"]), strict=False)
    flannel = dict(line.split("=", 1) for line in run(*worker, "cat", "/run/flannel/subnet.env").splitlines() if "=" in line)
    cluster_network = ipaddress.IPv4Network(flannel["FLANNEL_NETWORK"])
    subnet = ipaddress.IPv4Network(args.control_subnet)
    if (not pod_network.subnet_of(cluster_network) or subnet.prefixlen != 29 or
            subnet.overlaps(cluster_network) or not subnet.is_private):
        raise ValueError("control link requires a private /29 outside the tenant cluster pod pool")
    for image in (args.dhcp_image, args.fmds_image):
        if not re.fullmatch(r"[^@\s]+@sha256:[a-f0-9]{64}", image):
            raise ValueError("stock ARM64 images must be specified by registry digest")
    if not re.fullmatch(r"[a-z0-9][a-z0-9-]{0,37}", args.name):
        raise ValueError("invalid per-tray compose project")
    api = ipaddress.IPv4Address(args.api_ip)
    pool = instance["expanded_devices"]["root"]["pool"]
    storage = json.loads(run("incus", "query", "/1.0/storage-pools/" + pool))
    if storage["driver"] != "dir":
        raise ValueError("Spark software harness requires an Incus directory storage pool")
    volume = node if project == "default" else project + "_" + node
    forge = Path(storage["config"]["source"]) / "containers" / volume / "rootfs/opt/forge"
    for key in ("machine_cert.pem", "machine_cert.key", "forge_root.pem"):
        if not (forge / key).is_file():
            raise ValueError("waiting for the DPU agent machine certificate and CA")
    short = hashlib.sha256((project + "/" + node).encode()).hexdigest()[:10]
    bridge = "ms" + short
    nic = {"name": "nico-svc0", "nictype": "bridged", "parent": bridge, "type": "nic"}
    previous = instance["expanded_devices"].get("mirage-services")
    if previous and previous != nic:
        raise ValueError("the selected worker has a conflicting service NIC")
    control = args.name + "-control"
    if control in run("docker", "network", "ls", "--format", "{{.Name}}").splitlines():
        existing, = json.loads(run("docker", "network", "inspect", control))
        if (existing["Labels"].get("com.docker.compose.project") != args.name or
                existing["Options"].get("com.docker.network.bridge.name") != bridge or
                existing["IPAM"]["Config"][0]["Subnet"] != str(subnet)):
            raise ValueError("the selected control network belongs to a different worker or subnet")
    dhcp_ip, worker_ip, fmds_ip = str(subnet[2]), str(subnet[3]), str(subnet[5])
    env = dict(os.environ, DHCP_IMAGE=args.dhcp_image, FMDS_IMAGE=args.fmds_image,
               FORGE_DIR=str(forge), DHCP_IP=dhcp_ip, FMDS_IP=fmds_ip, WORKER_IP=worker_ip, API_IP=str(api),
               CONTROL_SUBNET=str(subnet), CONTROL_BRIDGE=bridge, COMPOSE_PROJECT_NAME=args.name)
    compose = ["docker", "compose", "-p", args.name, "-f", str(Path(__file__).with_name("compose.yaml"))]
    subprocess.run([*compose, "up", "-d"], env=env, check=True)
    fmds = subprocess.check_output([*compose, "ps", "-q", "fmds"], env=env, text=True).strip()
    pid = run("docker", "inspect", "--format", "{{.State.Pid}}", fmds)
    # An Incus rootfs rebuild can put a new directory at the same path.
    # Compose compares the configured path, while an open bind holds the inode.
    if not forge.samefile(Path("/proc") / pid / "root/opt/forge"):
        subprocess.run([*compose, "up", "-d", "--force-recreate", "fmds"], env=env, check=True)
    if previous is None:
        run(*incus, "config", "device", "add", node, "mirage-services", "nic",
            *[f"{k}={v}" for k, v in nic.items() if k != "type"])
    networkd = f"[Match]\nName=nico-svc0\n[Network]\nAddress={worker_ip}/{subnet.prefixlen}\nLinkLocalAddressing=no\n"
    run(*incus, "file", "push", "--mode", "0644", "-", node + "/etc/systemd/network/20-mirage-services.network",
        input=networkd)
    run(*worker, "networkctl", "reload")
    run(*worker, "networkctl", "reconfigure", "nico-svc0")
    # Docker internal bridges admit traffic from their own subnet. Translate
    # only this worker's pod traffic going to its software service link.
    rule = f"POSTROUTING -s {cluster_network} -d {subnet} -o nico-svc0 -j SNAT --to-source {worker_ip}"
    unit = f"""[Unit]
Description=Route Mirage DPU pod traffic to its private software services
After=network-online.target
[Service]
Type=oneshot
RemainAfterExit=yes
ExecStart=/bin/sh -ec '/usr/sbin/iptables -w -t nat -C {rule} || /usr/sbin/iptables -w -t nat -A {rule}'
ExecStop=-/usr/sbin/iptables -w -t nat -D {rule}
[Install]
WantedBy=multi-user.target
"""
    name = "mirage-network-services.service"
    run(*incus, "file", "push", "--mode", "0644", "-", node + "/etc/systemd/system/" + name, input=unit)
    run(*worker, "systemctl", "daemon-reload")
    run(*worker, "systemctl", "enable", "--now", name)
    ident = subprocess.check_output([*compose, "ps", "-q", "dhcp"], text=True, env=env).strip()
    print(json.dumps({"node": node, "dhcpIP": dhcp_ip, "fmdsIP": fmds_ip, "controlBridge": bridge, "podNetwork": str(pod_network),
                      "dhcpContainer": ident, "memoryLimit": config.get("limits.memory")}), flush=True)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    for arg in ("project", "node", "fleet", "chassis", "name", "dhcp-image", "fmds-image", "api-ip", "control-subnet"):
        parser.add_argument("--" + arg, required=True)
    deploy(parser.parse_args())
