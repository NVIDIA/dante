# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Wire the management Ethernet NIC to the rack ToR and retire older controller hardware."""

import hashlib
import ipaddress
import json
import re
from pathlib import Path
import uuid
import subprocess
from urllib.parse import parse_qs, urlsplit

OWNER = "user.dsx.management"
ROLE = "user.dsx.role"
DPU = "dsx-management-dpu01"
BMC = DPU + "-bmc"
PORTS = {
    DPU: {"hostpf0": "tenant0", "p0": "dsx-bf-p0", "p1": "dsx-bf-p1"},
    BMC: {"bmc0": "dsx-bf-oob"},
}
# Older installations have a dedicated pair. Only inspect these to migrate or delete.
RETIRED = {
    "dsx-management-tor-a": {"swp1": "dsx-bf-p0", "fabric0": "dsx-bf-fabric"},
    "dsx-management-tor-b": {"swp1": "dsx-bf-p1", "fabric0": "dsx-bf-fabric"},
}
LEGACY_NAMES = {DPU: "dsx-management-bluefield", BMC: "dsx-management-bluefield-bmc"}
ROLES = {DPU: "dpu-os", BMC: "dpu-bmc",
         "dsx-management-tor-a": "mirage-tor", "dsx-management-tor-b": "mirage-tor"}
LEGACY_ROLES = {DPU: "site-controller-dpu", BMC: "site-controller-dpu-bmc",
         "dsx-management-tor-a": "site-controller-tor-a", "dsx-management-tor-b": "site-controller-tor-b"}
INCUS = ["incus", "--project", "default"]


def cli(*args):
    prefix = ["incus"] if args[0] == "query" else INCUS
    return subprocess.check_output([*prefix, *args], text=True, timeout=240).strip()


PORT_FOR_NETWORK = {"tenant0": "swp-m0", "dsx-bf-p0": "swp-m0", "dsx-bf-p1": "swp-m1"}
ATTACHMENT = "user.dsx.controller-attachment"


def shared_port_reference(ref, network, token):
    uri = urlsplit(ref)
    scope = parse_qs(uri.query, keep_blank_values=True)
    if uri.scheme or uri.netloc or uri.fragment or scope not in ({}, {"project": ["default"]}, {"project": ["dsx-os-sim"]}):
        return False
    match = re.fullmatch(r"/1.0/instances/([a-z0-9][a-z0-9-]*)", uri.path)
    if not match or match[1] in {*PORTS, *RETIRED, *LEGACY_NAMES.values()}:
        return False
    project = scope.get("project", ["default"])[0]
    obj = json.loads(cli("query", uri.path + "?project=" + project))
    cfg = obj["config"]
    key = PORT_FOR_NETWORK[network]
    dev = obj["devices"].get(key, {})
    return (cfg.get(ROLE) == "mirage-tor" and bool(cfg.get("user.dsx.router-fleet"))
            and cfg.get(ATTACHMENT) == hashlib.sha256(token.encode()).hexdigest()
            and (dev.get("type"), dev.get("network"), dev.get("name")) == ("nic", network, key))


def bind_router(kubeconfig, project, name, fleet):
    # The host-side Incus bridge is also visible inside the management system container.
    path = Path(kubeconfig)
    deploy_id = str(uuid.UUID(path.parent.name))
    root = Path("/var/lib/dsx-mirage-management")
    if path != root / deploy_id / "kubeconfig" or (root / "active").read_text().strip() != deploy_id:
        raise ValueError("unexpected management deployment")
    record = json.loads(path.with_name("state.json").read_bytes())
    if record["phase"] != "ready" or record["id"] != deploy_id:
        raise ValueError("management deployment is not ready")
    fabric = record.get("controller_fabric")
    if not fabric:
        return
    token = record["token"]
    nodes, nets = _inventory(token, record["pool"], fabric.get("image"))
    if "tenant0" not in nets:
        raise ValueError("management Ethernet network missing")
    router = json.loads(cli("query", "/1.0/instances/" + name + "?project=" + project))
    cfg = router["config"]
    marker = hashlib.sha256(token.encode()).hexdigest()
    if (router["type"] != "container" or cfg.get(ROLE) != "mirage-tor" or cfg.get("user.dsx.router-fleet") != fleet
            or cfg.get(ATTACHMENT, marker) != marker):
        raise ValueError("unexpected workshop router owner")
    def tor(*args):
        return subprocess.check_output(["incus", "--project", project, *args], text=True, timeout=120).strip()

    # Validate both the historical and current port layout before changing either.
    for network, key in PORT_FOR_NETWORK.items():
        for ref in nets.get(network, {}).get("used_by", []):
            if shared_port_reference(ref, network, token):
                uri = urlsplit(ref)
                if uri.path != "/1.0/instances/" + name or parse_qs(uri.query).get("project", ["default"]) != [project]:
                    raise ValueError("another router already uses the management link")
    obsolete = []
    for key in ("swp-m0", "swp-m1"):
        dev = router["devices"].get(key)
        if dev is None:
            continue
        network = dev.get("network")
        if (cfg.get(ATTACHMENT) != marker or PORT_FOR_NETWORK.get(network) != key
                or dev.get("type") != "nic" or dev.get("name") != key or network not in nets):
            raise ValueError("unexpected workshop router port: " + key)
        if network != "tenant0":
            obsolete.append(key)
    tor("config", "set", name, ATTACHMENT + "=" + marker)
    for key in obsolete:
        tor("config", "device", "remove", name, key)
    if router["devices"].get("swp-m0", {}).get("network") != "tenant0":
        tor("config", "device", "add", name, "swp-m0", "nic", "network=tenant0", "name=swp-m0")
    subnet = ipaddress.IPv4Network(fabric["subnet"])
    subprocess.run(["modprobe", "vrf"], check=True)
    script = ("#!/bin/sh\nset -eu\n"
              "ip link show vrf-site >/dev/null 2>&1 || ip link add vrf-site type vrf table 1065\n"
              "ip link set vrf-site up\n"
              "ip link show br-site >/dev/null 2>&1 || ip link add br-site type bridge\n"
              "ip link set br-site master vrf-site up\n"
              "ip link set swp-m0 master br-site up\n"
              f"ip addr replace {subnet[3]}/29 dev br-site\n")
    unit = ("[Unit]\nDescription=Mirage workshop ToR management ports\n"
            "After=systemd-udev-trigger.service\n"
            "[Service]\nType=oneshot\nExecStart=/usr/local/sbin/dsx-site-ports\n"
            "RemainAfterExit=yes\n[Install]\nWantedBy=multi-user.target\n")
    for dest, content, mode in (("/usr/local/sbin/dsx-site-ports", script, "0755"),
            ("/etc/systemd/system/dsx-site-ports.service", unit, "0644")):
        subprocess.run(["incus", "--project", project, "file", "push", "-", name+dest, "--mode", mode],
                       input=content, text=True, check=True, timeout=60)
    tor("exec", name, "--", "systemctl", "daemon-reload")
    tor("exec", name, "--", "systemctl", "enable", "dsx-site-ports.service")
    tor("exec", name, "--", "systemctl", "restart", "dsx-site-ports.service")
    subprocess.run(["ping", "-I", "tenant0", "-c", "3", "-W", "2", str(subnet[3])],
                   check=True, timeout=12, stdout=subprocess.DEVNULL)
    # Delete legacy equipment only after verifying its replacement end to end.
    for node in nodes.values():
        cli("delete", node["name"], "--force")
    for net in sorted(legacy_networks() & nets.keys()):
        cli("network", "delete", net)


def legacy_networks():
    return {v for ports in (*PORTS.values(), *RETIRED.values()) for v in ports.values()} - {"tenant0"}


def _inventory(token, pool, image):
    networks = {x["name"]: x for x in json.loads(cli("network", "list", "--format=json"))}
    inventory = {x["name"]: x for x in json.loads(cli("list", "--format=json"))}
    nodes = {}
    all_ports = {**PORTS, **RETIRED}
    for name, ports in all_ports.items():
        node = inventory.get(name)
        legacy = inventory.get(LEGACY_NAMES.get(name))
        if node and legacy:
            raise ValueError("both current and legacy controller names exist: " + name)
        node = node or legacy
        if not node:
            continue
        cfg = node["config"]
        if (not token or cfg.get(OWNER) != token or cfg.get(ROLE) not in (ROLES[name], LEGACY_ROLES[name])
                or cfg.get("user.dsx.controller") != "dsx-management"
                or (name in (DPU, BMC) and cfg.get("user.dsx.chassis") not in (None, "dsx-management")) or node["type"] != "container"
                or not image or cfg.get("volatile.base_image") != image or cfg.get("security.privileged") == "true"
                or node["devices"].get("root", {}).get("pool") != pool or node.get("profiles")):
            raise ValueError("foreign or changed controller fabric instance: " + name)
        nodes[name] = node
        for key, nic in node["devices"].items():
            if key == "root":
                continue
            if key not in ports or (nic.get("type"), nic.get("network"), nic.get("name")) != ("nic", ports[key], key):
                raise ValueError("unexpected controller fabric device: " + name + "/" + key)
    for name in {v for ports in all_ports.values() for v in ports.values()}:
        net = networks.get(name)
        if not net:
            continue
        if (not token or net.get("type") != "bridge" or not net.get("managed") or net["config"].get(OWNER) != token
                or net["config"].get(ROLE) != "site-controller-link" or net["config"].get("bridge.external_interfaces")):
            raise ValueError("foreign controller fabric network: " + name)
        expected = {"/1.0/instances/" + node["name"] for key, node in nodes.items() if name in all_ports[key].values()}
        for item in net["used_by"]:
            if name in PORT_FOR_NETWORK and shared_port_reference(item, name, token):
                continue
            uri = urlsplit(item)
            if (uri.path not in expected or uri.scheme or uri.netloc or uri.fragment
                    or parse_qs(uri.query, keep_blank_values=True) not in ({}, {"project": ["default"]})):
                raise ValueError("foreign attachment on " + name)
    return nodes, networks


def reconcile(token, pool, image, cidr, action):
    subnet = ipaddress.IPv4Network(cidr)
    if subnet.prefixlen != 28:
        raise ValueError("management Ethernet requires an aligned IPv4 /28")
    nodes, networks = _inventory(token, pool, image)
    if action == "delete":
        for net in PORT_FOR_NETWORK:
            if any(shared_port_reference(ref, net, token) for ref in networks.get(net, {}).get("used_by", [])):
                raise ValueError("remove the attached workshop router before management cleanup")
        for node in nodes.values():
            cli("delete", node["name"], "--force")
        for name in sorted((legacy_networks() | {"tenant0"}) & networks.keys()):
            cli("network", "delete", name)
        return
    for route in json.loads(subprocess.check_output(["ip", "-j", "-4", "route", "show", "table", "all"])):
        dst = route.get("dst", "default")
        if dst == "default" or not ipaddress.IPv4Network(dst, strict=False).overlaps(subnet):
            continue
        dev = route.get("dev")
        if dev not in ("tenant0", "dsx-bf-oob") or dev not in networks or networks[dev]["config"].get(OWNER) != token:
            raise ValueError("controller network overlaps host route: " + dst)
    config = {"ipv4.address": str(subnet[1]) + "/29", "ipv6.address": "none",
              "ipv4.dhcp": "false", "ipv4.nat": "false", "ipv4.routing": "false"}
    if "tenant0" in networks:
        if any(networks["tenant0"]["config"].get(k) != v for k, v in config.items()):
            raise ValueError("controller network configuration changed: tenant0")
    elif action == "prepare":
        cli("network", "create", "tenant0", OWNER+"="+token, ROLE+"=site-controller-link",
            *(k+"="+v for k,v in config.items()))
