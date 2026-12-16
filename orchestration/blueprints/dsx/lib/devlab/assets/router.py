# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Manage a fleet-scoped Incus eBGP router and one isolated Ethernet segment per link."""

import base64
from concurrent.futures import ThreadPoolExecutor
import fcntl
from itertools import groupby
import hashlib
import json
import os
import ipaddress
import re
from pathlib import Path
import shlex
import shutil
import subprocess
import sys
from urllib.parse import parse_qs, urlsplit
from uuid import UUID


def run(*cmd, data=None):
    result = subprocess.run(cmd, input=data, capture_output=True, text=True, timeout=360)
    if result.stderr:
        print(result.stderr, file=sys.stderr, end="")
    result.check_returncode()
    return result.stdout.strip()


def incus(*args):
    if args[0] == "query":
        return run("incus", "query", args[1] + "?project=" + os.environ.get("INCUS_PROJECT", "default"))
    if args[0] in ("storage", "network", "image"):
        return run("incus", "--project", "default", *args)
    return run("incus", *args)


def inside(name, *args, data=None, reconcile=False):
    try:
        return run("incus", "exec", name, "--", *args, data=data)
    except subprocess.CalledProcessError as error:
        if not reconcile:
            raise
        # Incus may expose the veth while it still prevents new processes in
        # the worker's cgroup. These link operations are safe to reconcile.
        errors = (error.stderr or "").splitlines()
        # A DPF power cycle can kill the probe while its original veth is
        # still visible. Reconcile the worker and its attachments again.
        if error.returncode == 137 or errors == ["Error: Instance is not running"]:
            return None
        if error.returncode == 255 and "Error: Failed to retrieve PID of executing child process" in errors:
            return None
        if error.returncode == 2 and any(line.endswith(": Cannot fork") for line in errors):
            return None
        raise


def links(fleet, workers):
    for index, worker in enumerate(sorted(workers), 1):
        for side in range(2):
            nic = f"p{side}"
            digest = hashlib.sha256(f"{fleet}/{worker}/{nic}".encode()).hexdigest()
            yield worker, nic, "mr" + digest[:12], f"swp{index}{'b' if side else 'a'}"


def fabric_links(cfg, fleet):
    """Return the same port map for prepare, readiness and teardown."""
    if not cfg.get("switches"):
        return {cfg["name"]: list(links(fleet, cfg["workers"]))}
    switches = {}
    occupied = set()
    uplinks = set()
    router_ids = set()
    for switch in cfg["switches"]:
        name = switch["name"]
        router_id = ipaddress.IPv4Address(switch["router_id"])
        if (not re.fullmatch(r"[a-z][a-z0-9-]{0,61}[a-z0-9]", name)
                or name in switches or router_id in router_ids or name in cfg["workers"]):
            raise ValueError("invalid Ethernet switch identity: " + name)
        router_ids.add(router_id)
        ports = switches[name] = []
        for cable in switch["ports"]:
            node, nic, port = cable["instance"], cable["nic"], cable["port"]
            if (not re.fullmatch(r"[a-z][a-z0-9-]{0,61}[a-z0-9]", node) or not re.fullmatch(r"swp[1-9][0-9]{0,2}", port)
                    or nic not in ("p0", "p1", "oob", "nvos-mgmt")
                    or (name, port) in occupied or (node, nic) in occupied):
                raise ValueError(f"invalid or reused Ethernet cable {name}/{port} {node}/{nic}")
            occupied.update(((name, port), (node, nic)))
            if node in cfg["workers"]:
                uplinks.add((node, nic))
            digest = hashlib.sha256(f"{fleet}/{node}/{nic}".encode()).hexdigest()
            ports.append((node, nic, "mr" + digest[:12], port))
    if cfg["name"] not in switches or uplinks != {(w, p) for w in cfg["workers"] for p in ("p0", "p1")}:
        raise ValueError("Ethernet inventory does not cover the selected workers and management ToR")
    return switches


def parallel(operation, items):
    with ThreadPoolExecutor(max_workers=4) as pool:
        return list(pool.map(operation, items))


def worker_links(attachments):
    # Both interfaces modify the same Incus instance configuration.
    return [list(group) for _, group in groupby(attachments, key=lambda link: link[0])]


def netconf(asn, router_id, ports):
    lines = [
        "frr defaults datacenter",
        "hostname devlab-tor",
        "log syslog informational",
        "service integrated-vtysh-config",
        f"router bgp {asn}",
        f" bgp router-id {router_id}",
        " no bgp ebgp-requires-policy",
        " bgp network import-check",
        " neighbor WORKERS peer-group",
        " neighbor WORKERS remote-as external",
    ]
    lines.extend(f" neighbor {port} interface peer-group WORKERS" for port in ports)
    for family in ("ipv4 unicast", "ipv6 unicast", "l2vpn evpn"):
        lines.extend([f" address-family {family}", "  neighbor WORKERS activate"])
        if family == "ipv4 unicast":
            # A tenant-configured DPU's FORGE_FROM_UNDERLAY filter accepts
            # only the default. Originate it while the ToR has an uplink route.
            lines.append("  network 0.0.0.0/0")
            lines.append(f"  network {router_id}/32")
        lines.append(" exit-address-family")
    return "\n".join(lines + ["exit", "end", ""])


OWNER = "user.dsx.fleet"
ROLE = "user.dsx.role"


class IncompleteIncusConfig(ValueError):
    """Incus listed an object before its configuration was available."""


def objects(kind):
    return {o["name"]: o for o in json.loads(incus(*kind, "list", "--format=json"))}


def owned(obj, fleet, role=None):
    if not obj:
        return
    config = obj["config"]
    if config is None:
        raise IncompleteIncusConfig(obj["name"])
    if (
        config.get("user.dsx.router-fleet" if role == "devlab-tor" else OWNER) != fleet
        or (role and config.get(ROLE) != role)
    ):
        raise ValueError("foreign Incus object: " + obj["name"])


def device(node, key, name, network):
    devices = json.loads(incus("query", "/1.0/instances/" + node))["devices"]
    existing = devices.get(key)
    if existing is None:
        incus(
            "config",
            "device",
            "add",
            node,
            key,
            "nic",
            "network=" + network,
            "name=" + name,
        )
    elif (
        existing.get("type") != "nic"
        or existing.get("network") != network
        or existing.get("name") != name
    ):
        raise ValueError(f"foreign NIC {node}/{key}")


def ensure_router_image(fingerprint, fleet):
    """Resolve the profile's exact base image in the shared default project."""
    if not re.fullmatch(r"[0-9a-f]{64}", fingerprint):
        raise ValueError("router base requires a full Incus fingerprint")

    def available():
        images = json.loads(incus("image", "list", fingerprint, "--format=json"))
        return any(image["fingerprint"] == fingerprint for image in images)

    if available():
        return
    try:
        incus("image", "copy", "images:" + fingerprint, "local:", "--target-project", "default")
    except subprocess.CalledProcessError:
        if available():  # A concurrent deployment can finish the same copy.
            return
        raise
    if not available():
        raise RuntimeError("Incus did not return the requested router image " + fingerprint)
    incus("image", "set-property", fingerprint, "dsx.router-source-fleet=" + fleet)


def setup(cfg, fleet):
    fabric = fabric_links(cfg, fleet)
    ensure_router_image(cfg["image_fingerprint"], fleet)
    settings = {s["name"]: s for s in cfg.get("switches", [])}
    for name, ports in fabric.items():
        setup_switch(cfg, fleet, name, ports, settings.get(name, {}))


def management_forwarding(bridge, fleet, *, remove=False):
    """Keep the owned management bridge reachable with Docker's DROP policy."""
    expected = "dsx" + hashlib.sha256(fleet.encode()).hexdigest()[:9]
    if bridge != expected:
        raise ValueError("unexpected fleet management bridge: " + bridge)
    if not shutil.which("iptables"):
        return
    command = ["iptables", "-w", "5"]
    chain = subprocess.run(command + ["-S", "DOCKER-USER"], capture_output=True, text=True)
    if chain.returncode:
        if "No chain/target/match" in chain.stderr or "does not exist" in chain.stderr:
            return
        chain.check_returncode()
    comment = "dsx-devlab:" + fleet + ":" + bridge
    rules = [
        ["-i", bridge, "-m", "comment", "--comment", comment, "-j", "ACCEPT"],
        ["-o", bridge, "-m", "conntrack", "--ctstate", "RELATED,ESTABLISHED",
         "-m", "comment", "--comment", comment, "-j", "ACCEPT"],
    ]
    for rule in rules:
        present = subprocess.run(command + ["-C", "DOCKER-USER", *rule],
                                 capture_output=True, text=True)
        if present.returncode not in (0, 1):
            present.check_returncode()
        if remove:
            if present.returncode == 0:
                run(*command, "-D", "DOCKER-USER", *rule)
        elif present.returncode == 1:
            run(*command, "-I", "DOCKER-USER", "1", *rule)


def fabric_forwarding(bridge, fleet, worker, nic, *, remove=False):
    """Allow only same-link bridge traffic through Docker's forwarding chains."""
    expected = "mr" + hashlib.sha256(f"{fleet}/{worker}/{nic}".encode()).hexdigest()[:12]
    if bridge != expected:
        raise ValueError("unexpected fleet fabric bridge: " + bridge)
    rule = ["-i", bridge, "-o", bridge, "-m", "comment", "--comment",
            "dsx-devlab-fabric:" + fleet + ":" + bridge, "-j", "ACCEPT"]
    for binary in ("iptables", "ip6tables"):
        if not shutil.which(binary):
            continue
        command = [binary, "-w", "5"]
        chain = subprocess.run(command + ["-S", "DOCKER-USER"], capture_output=True, text=True)
        if chain.returncode:
            if "No chain/target/match" in chain.stderr or "does not exist" in chain.stderr:
                continue
            chain.check_returncode()
        present = subprocess.run(command + ["-C", "DOCKER-USER", *rule], capture_output=True, text=True)
        if present.returncode not in (0, 1):
            present.check_returncode()
        if remove and present.returncode == 0:
            run(*command, "-D", "DOCKER-USER", *rule)
        elif not remove and present.returncode == 1:
            run(*command, "-I", "DOCKER-USER", "1", *rule)


def setup_switch(cfg, fleet, name, switches, settings):
    image = cfg["image_fingerprint"]
    # The management network supplies DNS and package access. The six fabric
    # segments have no host addresses, DHCP, NAT or external attachments.
    mgmt = "dsx" + hashlib.sha256(fleet.encode()).hexdigest()[:9]
    nets = objects(["network"])
    with open("/run/lock/dsx-devlab-incus.lock", "a") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX)
        for kind, props in [
            ("storage", ["dir"]),
            ("network", ["ipv4.address=auto", "ipv4.nat=true", "ipv6.address=none"]),
        ]:
            obj = objects([kind]).get(mgmt)
            owned(obj, fleet)
            if not obj:
                incus(kind, "create", mgmt, *props, OWNER + "=" + fleet)
        management_forwarding(mgmt, fleet)
    def prepare_segment(link):
        worker, nic, segment, _ = link
        obj = nets.get(segment)
        owned(obj, fleet, "devlab-link")
        if not obj:
            incus(
                "network",
                "create",
                segment,
                "ipv4.address=none",
                "ipv6.address=none",
                "bridge.mtu=9216",
                OWNER + "=" + fleet,
                ROLE + "=devlab-link",
            )
        elif any(
            obj["config"].get(k) != v
            for k, v in {
                "bridge.mtu": "9216",
                "ipv4.address": "none",
                "ipv6.address": "none",
            }.items()
        ):
            raise ValueError("fabric segment configuration changed: " + segment)
        fabric_forwarding(segment, fleet, worker, nic)
    parallel(prepare_segment, switches)
    node = objects([]).get(name)
    owned(node, fleet, "devlab-tor")
    if not node:
        incus(
            "init",
            image,
            name,
            "--no-profiles",
            "--storage",
            mgmt,
            "--network",
            mgmt,
            "-c",
            "security.nesting=true",
            "-c",
            "security.privileged=false",
            "-c",
            "user.dsx.router-fleet=" + fleet,
            "-c",
            ROLE + "=devlab-tor",
            "-c",
            "limits.cpu=1",
            "-c",
            "limits.memory=1GiB",
        )
    elif node["config"].get("volatile.base_image") != image:
        raise ValueError("router base image changed")
    elif node["config"].get("security.privileged") == "true":
        raise ValueError("router must be unprivileged")
    elif node["config"].get("security.nesting") != "true":
        incus("config", "set", name, "security.nesting=true")
        if node["status"] == "Running":
            incus("restart", name)
    incus("config", "set", name, "user.dsx.workshop="+fleet)
    if settings:
        incus("config", "set", name, "user.dsx.equipment="+name, "user.dsx.rack="+settings["rack"])
    for _, _, segment, port in switches:
        device(name, port, port, segment)
    if incus("list", name, "-c", "s", "--format=csv") != "RUNNING":
        incus("start", name)
    inside(
        name,
        "sh",
        "-ec",
        """
for i in $(seq 1 30); do test -S /run/systemd/private && break; sleep 1; done
install -d /etc/systemd/network
printf '[Match]\\nName=eth0\\n[Network]\\nDHCP=ipv4\\n' >/etc/systemd/network/10-devlab-mgmt.network
systemctl unmask systemd-networkd
if systemctl is-failed --quiet systemd-networkd; then systemctl reset-failed systemd-networkd; fi
systemctl enable --now systemd-networkd >/dev/null
if ! ip -4 route show default dev eth0 | grep -q via; then systemctl restart systemd-networkd; fi
for i in $(seq 1 30); do ip -4 route show default dev eth0 | grep -q via && break; sleep 1; done
gateway=$(ip -4 route show default dev eth0 | awk 'NR==1 {print $3}')
test -n "$gateway"
printf 'nameserver %s\\n' "$gateway" >/etc/resolv.conf
if ! command -v vtysh >/dev/null || ! command -v ethtool >/dev/null; then apt-get -qq update >&2; DEBIAN_FRONTEND=noninteractive apt-get -qy install --no-install-recommends frr ethtool >&2; fi
sed -i 's/^bgpd=no$/bgpd=yes/' /etc/frr/daemons
sysctl -qw net.ipv4.ip_forward=1 net.ipv6.conf.all.forwarding=1
""",
    )
    def configure_port(link):
        _, _, segment, port = link
        if not configure_link(name, port, port, segment):
            raise RuntimeError(f"Incus has not attached {name}/{port}")
        inside(name, "ip", "link", "set", "dev", port, "mtu", "9216", "up")
        # The worker receives complete Ethernet frames in its userspace datapath.
        inside(name, "ethtool", "-K", port, "tx", "off")
    parallel(configure_port, switches)
    bgp_ports = [port for _, nic, _, port in switches if nic in ("p0", "p1")]
    if len(bgp_ports) != len(switches):
        inside(name, "sh", "-ec", "ip link show br-oob >/dev/null 2>&1 || ip link add br-oob type bridge; ip link set br-oob up")
        for _, nic, _, port in switches:
            if nic not in ("p0", "p1"):
                inside(name, "ip", "link", "set", port, "master", "br-oob")
    router_id = settings.get("router_id", cfg["router_id"])
    inside(name, "ip", "address", "replace", router_id + "/32", "dev", "lo")
    inside(
        name,
        "sh",
        "-ec",
        """
t=$(mktemp /etc/frr/.devlab.XXXXXXXX); trap 'rm -f "$t"' EXIT
cat >"$t"; /usr/bin/vtysh -C -f "$t"
if ! cmp -s "$t" /etc/frr/frr.conf; then install -o frr -g frr -m 0640 "$t" /etc/frr/frr.conf; systemctl restart frr; else systemctl start frr; fi
""",
        data=netconf(cfg["asn"], router_id, bgp_ports),
    )

    if name == cfg["name"] and (path := cfg.get("management_kubeconfig")):
        import ethernet
        # Serialize cross-project changes with management prepare and full cleanup.
        fd = os.open("/run", os.O_RDONLY)
        try:
            fcntl.flock(fd, fcntl.LOCK_EX)
            ethernet.bind_router(path, os.environ.get("INCUS_PROJECT", "default"), name, fleet)
        finally:
            os.close(fd)


def configure_link(node, key, nic, segment):
    host = incus("config", "get", node, "volatile." + key + ".host_name")
    # A DPF reboot releases the veth before Incus publishes its replacement.
    if not host:
        return None
    try:
        (upstream,) = json.loads(run("ip", "-j", "link", "show", "dev", host))
        probe = inside(node, "ip", "-j", "link", "show", "dev", nic, reconcile=True)
        if probe is None:
            return None
        (iface,) = json.loads(probe)
    except subprocess.CalledProcessError:
        if incus("config", "get", node, "volatile." + key + ".host_name") != host:
            return None
        raise
    if (
        upstream.get("master") != segment
        or iface.get("link_index") != upstream["ifindex"]
    ):
        raise ValueError("unverified endpoint: " + node + "/" + nic)
    # A hot-plugged veth can retain the host default MTU even when the Incus
    # network specifies a jumbo MTU. Configure both ends and the actual bridge.
    if upstream["mtu"] != 9216:
        run("ip", "link", "set", host, "mtu", "9216")
    if iface["mtu"] != 9216 and inside(node, "ip", "link", "set", nic, "mtu", "9216", reconcile=True) is None:
        return None
    (bridge,) = json.loads(run("ip", "-j", "link", "show", "dev", segment))
    if bridge["mtu"] != 9216:
        run("ip", "link", "set", segment, "mtu", "9216")
    return iface["address"]


def chassis_inventory(cfg, fleet, nodes, nets):
    """Find companions by explicit worker binding, including interrupted creates."""
    result = {}
    for worker in cfg["workers"]:
        segment = "mh" + hashlib.sha256(f"{fleet}/{worker}".encode()).hexdigest()[:12]
        bridge = nets.get(segment)
        if not bridge:
            continue
        owned(bridge, fleet, "host-link")
        labels = bridge["config"]
        name = labels.get("user.dsx.chassis")
        if not name or labels.get("user.dsx.worker") != worker:
            raise ValueError("foreign chassis bridge " + segment)
        slot = labels.get("user.dsx.secondary-slot", "")
        if slot and (not slot.isdecimal() or len(slot) > 2 or labels.get("user.dsx.primary-worker") not in cfg["workers"]):
            raise ValueError("foreign secondary DPU binding " + segment)
        members = {}
        for role in ("host-os", "host-bmc", "dpu-bmc"):
            if slot and role != "dpu-bmc":
                continue
            instance = name + "-" + role + ("-" + slot if slot else "")
            obj = nodes.get(instance)
            if obj:
                owned(obj, fleet, role)
                if obj["type"] != "container" or any(obj["config"].get(k) != labels[k] for k in
                        ("user.dsx.chassis", "user.dsx.worker", "user.dsx.workshop")):
                    raise ValueError("foreign chassis companion " + instance)
                members[role] = instance
        if any(not instance_reference(ref, (worker, name+"-host-os")) for ref in bridge["used_by"]):
            raise ValueError("foreign attachment on chassis bridge " + segment)
        node = nodes.get(worker)
        owned(node, fleet)
        if node:
            for key, value in (("user.dsx.chassis", name), (ROLE, "dpu-os"), ("user.dsx.workshop", fleet)):
                if node["config"].get(key, value) != value:
                    raise ValueError("foreign chassis label on " + worker)
            nic = node.get("devices", {}).get("dsx-host")
            if nic and (nic.get("network"), nic.get("name"), nic.get("type")) != (segment, "hostpf0", "nic"):
                raise ValueError("foreign host PF on " + worker)
        result[worker] = (name, segment, members)
    return result


def connect_host(worker, chassis, fleet, config):
    name, segment, members = chassis
    secondary = bool(config.get("user.dsx.secondary-slot"))
    if len(members) != (1 if secondary else 3):
        return False
    labels = {"user.dsx.chassis": name, ROLE: "dpu-os", "user.dsx.workshop": fleet}
    missing = [key+"="+value for key, value in labels.items() if key not in config]
    if missing:
        incus("config", "set", worker, *missing)
    device(worker, "dsx-host", "hostpf0", segment)
    if not configure_link(worker, "dsx-host", "hostpf0", segment):
        return False
    host = name + "-host-os"
    if incus("list", host, "-c", "s", "--format=csv") == "RUNNING":
        if not configure_link(host, "tenant1" if secondary else "tenant", "tenant1" if secondary else "tenant0", segment):
            return False
    return inside(worker, "sh", "-ec", """
ip link set hostpf0 up
if ! test -S "${OVS_RUNDIR:-/var/run/openvswitch}/db.sock"; then echo pending; exit 0; fi
if ! ovs-vsctl --timeout=5 br-exists br-vpc; then echo pending; exit 0; fi
ovs-vsctl --timeout=5 --may-exist add-port br-vpc hostpf0
echo connected
""", reconcile=True) == "connected"


def reconcile(cfg, fleet):
    nodes = objects([])
    nets = objects(["network"])
    fabric = fabric_links(cfg, fleet)
    attachments = sorted(link for ports in fabric.values() for link in ports)
    switches = {link[2]: sw for sw, ports in fabric.items() for link in ports}
    try:
        for name, nic, segment, port in attachments:
            segment_obj = nets[segment]
            owned(segment_obj, fleet, "devlab-link")
            if not all(
                instance_reference(ref, (name, switches[segment]))
                for ref in segment_obj["used_by"]
            ):
                raise ValueError("foreign attachment on " + segment)
            owned(nodes.get(name), fleet)

        chassis = chassis_inventory(cfg, fleet, nodes, nets)
    except IncompleteIncusConfig as error:
        # A worker's configuration can be unavailable during a DPF power cycle.
        # Recheck ownership from a fresh snapshot before attaching anything.
        print(f"Waiting for Incus configuration for {error}", file=sys.stderr)
        print("DEVLAB_ROUTER_STATUS " + json.dumps({
            "ready": False, "established": 0, "expected": 2 * len(cfg["workers"]),
        }))
        return

    def attach_worker(group):
        worker = nodes.get(group[0][0])
        if not worker or worker["status"] != "Running":
            return False
        for name, nic, segment, port in group:
            if nic not in ("p0", "p1"):
                if worker["config"].get("user.dsx.workshop") != fleet or worker["config"].get(ROLE) not in (
                        "dpu-bmc", "host-bmc", "power-shelf", "nvlink-switch-tray"):
                    raise ValueError("foreign OOB endpoint " + name)
                device(name, "dsx-"+nic, nic, segment)
                if not configure_link(name, "dsx-"+nic, nic, segment):
                    return False
                inside(name, "ip", "link", "set", nic, "up")
                continue
            device(name, "dsx-" + nic, nic, segment)
            mac = configure_link(name, "dsx-" + nic, nic, segment)
            if not mac:
                return False
            bound = inside(
                name,
                "sh",
                "-ec",
                """
d=/var/lib/dsx/guestless-uplinks
install -d -m 0700 "$d"
t=$(mktemp "$d/.binding.XXXXXXXX"); printf '%s\\n' "$2" > "$t"; mv -T "$t" "$d/$1"
ip link set "$1" up
# The Incus NIC is available before the worker starts OVS. The next
# reconciliation attaches its port once the database and bridge exist.
if test -S "${OVS_RUNDIR:-/var/run/openvswitch}/db.sock" && command -v ovs-vsctl >/dev/null && ovs-vsctl br-exists br-sfc; then
 ovs-vsctl --may-exist add-port br-sfc "$1" -- set Interface "$1" type=system -- set Port "$1" external_ids:dpf-type=physical
fi
""",
                "bind",
                nic,
                mac,
                reconcile=True,
            )
            if bound is None:
                return False
        if name in chassis:
            return connect_host(name, chassis[name], fleet, worker["config"])
        return name not in cfg["workers"] or not cfg.get("require_chassis")

    try:
        ready = all(parallel(attach_worker, worker_links(attachments)))
    except subprocess.CalledProcessError as error:
        # Incus rejected a stale instance update. Recheck ownership, labels and
        # device bindings from a fresh snapshot on the next reconciliation.
        if (tuple(error.cmd[:2]) != ("incus", "config") or error.returncode != 1
                or not (error.stderr or "").startswith("Error: ETag doesn't match:")):
            raise
        ready = False
    total, peers_up = 0, 0
    for switch, ports in fabric.items():
        expected = {port for _, nic, _, port in ports if nic in ("p0", "p1")}
        if not expected:
            continue
        reply = json.loads(inside(switch, "vtysh", "-c", "show bgp summary json"))
        established = set(expected)
        for family in ("ipv4Unicast", "l2VpnEvpn"):
            peers = reply.get(family, {}).get("peers", {})
            established &= {p for p, v in peers.items() if v["state"] == "Established"}
            ready &= set(peers) == expected
        total += len(expected)
        peers_up += len(established)
    status = {"ready": ready and peers_up == total, "established": peers_up, "expected": total}
    print("DEVLAB_ROUTER_STATUS " + json.dumps(status))


def instance_reference(ref, allowed):
    uri = urlsplit(ref)
    project = os.environ.get("INCUS_PROJECT", "default")
    expected = {"project": [project]}
    scope = parse_qs(uri.query, keep_blank_values=True)
    return (
        not uri.scheme
        and not uri.netloc
        and not uri.fragment
        and uri.path in {"/1.0/instances/" + name for name in allowed}
        and (scope == expected or (not uri.query and project == "default"))
    )


def remove_power(fleet):
    remove_helper(fleet, "chassis-power", "chassis power", {"config.json", "power.py"})
    remove_helper(fleet, "bfb-bootstrap", "BFB bootstrap",
                  {"config.json", "completed.json", "enroll.lock", "bootstrap_workers.py", "prepare_simulated_nodes.py",
                   "join_guestless_workers.py", "guestless_worker_host.py", "native_dpu_bootstrap.py"})


def remove_helper(fleet, directory, description, files):
    root = Path("/var/lib/dsx") / directory / fleet
    unit = "dsx-" + directory + "-" + fleet
    units = [Path("/etc/systemd/system")/(unit+ext) for ext in (".timer", ".service")]
    for path in units:
        if path.is_symlink() or (path.exists() and not path.read_text().startswith(f"# Devlab {description}: {fleet}\n")):
            raise ValueError("foreign " + description + " unit")
    if root.is_symlink() or (root.exists() and (root.stat().st_uid != 0 or root.stat().st_mode & 0o077 or
            any(p.is_symlink() or not p.is_file() or p.name not in files for p in root.iterdir()))):
        raise ValueError("foreign " + description + " directory")
    if units[0].exists():
        run("systemctl", "disable", "--now", units[0].name)
    if units[1].exists():
        run("systemctl", "stop", units[1].name)
    if any(p.exists() for p in units):
        for p in units:
            p.unlink(missing_ok=True)
        run("systemctl", "daemon-reload")
    if root.exists():
        for p in root.iterdir():
            p.unlink()
        root.rmdir()


def delete_instance(name, node):
    # Capture the immutable instance UUID while it still exists. Only hardware
    # directories belonging to this particular Incus instance may be retired.
    import shutil
    from uuid import UUID
    directory = None
    if "devlab-hardware-json" in node.get("devices", {}):
        uid = str(UUID(node["config"]["volatile.uuid"]))
        directory = Path("/var/lib/dsx/devlab-hardware") / uid
        source = Path(node["devices"]["devlab-hardware-json"]["source"])
        if source.parent.parent != directory or source.name != "hardware.json":
            raise ValueError("unexpected hardware mount for " + name)
    # Stop the tray's emulator before deleting its instance. Its EK state
    # stays outside Incus until the owning instance is successfully removed.
    tpm_state = None
    if node["config"].get("user.dsx.role") == "host-os":
        uid = str(UUID(node["config"]["volatile.uuid"]))
        tpm_state = Path("/var/lib/swtpm/devlab") / uid
        if tpm_state.exists():
            unit = "devlab-vtpm-" + uid + ".service"
            if subprocess.run(["systemctl", "is-active", "--quiet", unit]).returncode == 0:
                run("systemctl", "stop", unit)
    incus("delete", name, "--force")
    if tpm_state is not None and tpm_state.exists():
        if tpm_state.is_symlink() or tpm_state.stat().st_uid != 0 or tpm_state.stat().st_mode & 0o077:
            raise ValueError("unexpected TPM state directory for " + name)
        shutil.rmtree(tpm_state)
    if tpm_state is not None:
        chassis = node["config"].get("user.dsx.chassis", "")
        if not re.fullmatch(r"[a-z0-9][a-z0-9-]{0,62}", chassis) or name != chassis + "-host-os":
            raise ValueError("unexpected chassis lock owner")
        for lockfile in (tpm_state.with_suffix(".lock"), Path("/run/lock") / ("devlab-" + chassis + "-userspace.lock")):
            if lockfile.exists():
                if lockfile.is_symlink() or lockfile.stat().st_uid != 0 or lockfile.stat().st_size != 0:
                    raise ValueError("unexpected chassis lock: " + str(lockfile))
                with lockfile.open() as lock:
                    fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
                    lockfile.unlink()
    if directory is not None and directory.exists():
        shutil.rmtree(directory)


def destroy(cfg, fleet):
    nodes = objects([])
    nets = objects(["network"])
    switch_ports = fabric_links(cfg, fleet)
    attachments = sorted(link for ports in switch_ports.values() for link in ports)
    switches = {link[2]: sw for sw, ports in switch_ports.items() for link in ports}
    for switch in switch_ports:
        owned(nodes.get(switch), fleet, "devlab-tor")
    for worker, nic, segment, port in attachments:
        obj = nets.get(segment)
        if not obj:
            continue
        owned(obj, fleet, "devlab-link")
        if not all(
            instance_reference(ref, (worker, switches[segment])) for ref in obj["used_by"]
        ):
            raise ValueError("foreign attachment on " + segment)
        owned(nodes.get(worker), fleet)
    chassis = chassis_inventory(cfg, fleet, nodes, nets)
    fabric = "cx" + hashlib.sha256(fleet.encode()).hexdigest()[:12]
    provisioning = "mp" + hashlib.sha256(fleet.encode()).hexdigest()[:9]
    if bridge := nets.get(provisioning):
        owned(bridge, fleet, "dpu-provisioning")
        if not all(instance_reference(ref, cfg["workers"]) for ref in bridge["used_by"]):
            raise ValueError("foreign attachment on DPU provisioning network " + provisioning)
        for worker in cfg["workers"]:
            node = nodes.get(worker)
            if node:
                owned(node, fleet)
                for key, device in node.get("devices", {}).items():
                    if device.get("network") == provisioning and (key, device.get("name"), device.get("type")) != ("nico-boot", "prov0", "nic"):
                        raise ValueError("unexpected provisioning device on " + worker)
    if (fabric not in nets and nets.get("connectx0", {}).get("config", {}).get(OWNER) == fleet):
        fabric = "connectx0"
    if bridge := nets.get(fabric):
        owned(bridge, fleet, "connectx-fabric")
        hosts = {members["host-os"] for _, _, members in chassis.values() if "host-os" in members}
        if not all(instance_reference(ref, hosts) for ref in bridge["used_by"]):
            raise ValueError("foreign attachment on ConnectX fabric " + fabric)
    companions = []
    chassis_names = {name for name, _, _ in chassis.values()}
    for name, node in nodes.items():
        config = node.get("config", {})
        if config.get(OWNER) == fleet and config.get(ROLE) == "tenant-os":
            selection = json.loads(config["user.dsx.boot-selection"])
            chassis_name = config.get("user.dsx.chassis")
            instance = str(UUID(selection["instance"]))
            if (node["type"] != "container" or chassis_name not in chassis_names
                    or name != f"{chassis_name}-tenant-{instance}"
                    or config.get("volatile.base_image") != selection["fingerprint"]):
                raise ValueError("unexpected tenant instance " + name)
            companions.append(name)
            continue
        if config.get(OWNER) != fleet or config.get(ROLE) not in ("nvlink-switch-tray", "power-shelf"):
            continue
        if node["type"] != "container" or config.get("user.dsx.equipment") != name or config.get("user.dsx.workshop") != fleet:
            raise ValueError("foreign rack device " + name)
        companions.append(name)
    remove_power(fleet)
    parallel(lambda name: delete_instance(name, nodes[name]), companions)
    # Remove the shared host once before deleting either of its PF bridges.
    hosts = {members.pop("host-os") for _, _, members in chassis.values() if "host-os" in members}
    parallel(lambda host: delete_instance(host, nodes[host]), hosts)
    def remove_chassis(entry):
        worker, (name, segment, members) = entry
        node = nodes.get(worker)
        if node and "dsx-host" in node.get("devices", {}):
            if node["status"] == "Running":
                inside(worker, "sh", "-ec", """
if command -v ovs-vsctl >/dev/null && test -S /var/run/openvswitch/db.sock; then
    ovs-vsctl --timeout=5 --if-exists del-port br-vpc hostpf0
fi
""")
            incus("config", "device", "remove", worker, "dsx-host")
        if node:
            for key in (ROLE, "user.dsx.chassis", "user.dsx.workshop", "user.dsx.power-receipt"):
                if key in node["config"]:
                    incus("config", "unset", worker, key)
        for instance in members.values():
            delete_instance(instance, nodes[instance])
        incus("network", "delete", segment)
    parallel(remove_chassis, list(chassis.items()))
    if fabric in nets:
        incus("network", "delete", fabric)
    if provisioning in nets:
        for worker in cfg["workers"]:
            device = (nodes.get(worker) or {}).get("devices", {}).get("nico-boot", {})
            if device.get("network") == provisioning:
                incus("config", "device", "remove", worker, "nico-boot")
        incus("network", "delete", provisioning)

    def detach_worker(group):
        for worker, nic, segment, _ in group:
            dev = nodes.get(worker, {}).get("devices", {}).get("dsx-" + nic, {})
            if (
                segment in nets
                and dev.get("type") == "nic"
                and dev.get("network") == segment
                and dev.get("name") == nic
            ):
                incus("config", "device", "remove", worker, "dsx-" + nic)

    parallel(detach_worker, worker_links([link for link in attachments if link[0] in cfg["workers"]]))
    for switch in switch_ports:
        if switch in nodes:
            incus("delete", switch, "--force")
    def remove_segment(link):
        worker, nic, segment, _ = link
        fabric_forwarding(segment, fleet, worker, nic, remove=True)
        incus("network", "delete", segment)
    parallel(remove_segment, [link for link in attachments if link[2] in nets])


def retire_workers(cfg, fleet):
    """Remove the tenant-specific kubelets and their host-side adapters on full teardown."""
    nodes = objects([])
    tables = {
        v["table"]["name"]
        for v in json.loads(run("nft", "-j", "list", "tables"))["nftables"]
        if v.get("table", {}).get("family") == "ip"
    }
    removals = []
    for worker in cfg["workers"]:
        node = nodes.get(worker)
        owned(node, fleet)
        if node and (
            node.get("type") != "container"
            or node["config"].get("security.privileged") == "true"
        ):
            raise ValueError("unexpected worker instance type: " + worker)
        table = (
            "dsx_vtep_"
            + hashlib.sha256((fleet + "/" + worker).encode()).hexdigest()[:16]
        )
        if table in tables:
            entries = json.loads(run("nft", "-j", "list", "table", "ip", table))[
                "nftables"
            ]
            if not any(
                e.get("table", {}).get("comment") == "dsx guestless " + worker
                for e in entries
            ):
                raise ValueError("foreign VTEP table: " + table)
        root = Path("/var/lib/dsx/forge-links") / worker
        unit = Path("/etc/systemd/system") / ("dsx-forge-" + worker + ".service")
        if root.is_symlink() or unit.is_symlink():
            raise ValueError("unexpected Forge relay symlink")
        if root.exists() or unit.exists():
            saved = root / unit.name
            files = {root / "relay.py", saved}
            if (
                not root.is_dir()
                or set(root.iterdir()) != files
                or any(f.is_symlink() or not f.is_file() for f in files)
            ):
                raise ValueError("unrecognized Forge relay directory: " + str(root))
            if unit.exists() and unit.read_bytes() != saved.read_bytes():
                raise ValueError("installed Forge relay differs: " + str(unit))
            (cmd,) = [
                shlex.split(l.removeprefix("ExecStart="))
                for l in saved.read_text().splitlines()
                if l.startswith("ExecStart=")
            ]
            if cmd[:6] != [
                "/usr/bin/python3",
                str(root / "relay.py"),
                "--node",
                worker,
                "--fleet",
                fleet,
            ]:
                raise ValueError("foreign Forge relay: " + str(unit))
        removals.append((node, worker, table, root, unit))
    def retire(removal):
        node, worker, table, root, unit = removal
        if unit.exists():
            run("systemctl", "disable", "--now", unit.name)
            unit.unlink()
            run("systemctl", "daemon-reload")
        if node:
            delete_instance(worker, node)
        if table in tables:
            run("nft", "delete", "table", "ip", table)
        if root.exists():
            (root / "relay.py").unlink()
            (root / unit.name).unlink()
            root.rmdir()

    parallel(retire, removals)
    management = "dsx" + hashlib.sha256(fleet.encode()).hexdigest()[:9]
    bridge = objects(["network"]).get(management)
    if bridge:
        owned(bridge, fleet)
        if (bridge["type"] != "bridge" or not bridge["managed"] or bridge["used_by"]
                or bridge["config"].get("bridge.external_interfaces")):
            raise ValueError("cannot retire the fleet management bridge: " + management)
    management_forwarding(management, fleet, remove=True)
    if bridge:
        incus("network", "delete", management)


if __name__ == "__main__":
    action, fleet, encoded = sys.argv[1:]
    cfg = json.loads(base64.b64decode(encoded))
    {
        "prepare": setup,
        "reconcile": reconcile,
        "destroy": destroy,
        "retire-workers": retire_workers,
    }[action](cfg, fleet)
