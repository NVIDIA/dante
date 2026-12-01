# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Manage a fleet-scoped Incus eBGP router and one isolated Ethernet segment per link."""

import base64
from concurrent.futures import ThreadPoolExecutor
import fcntl
from itertools import groupby
import hashlib
import json
from pathlib import Path
import shlex
import subprocess
import sys
from urllib.parse import parse_qs, urlsplit


def run(*cmd, data=None):
    return subprocess.check_output(cmd, input=data, text=True, timeout=360).strip()


def incus(*args):
    return run("incus", *args)


def inside(name, *args, data=None):
    return run("incus", "exec", name, "--", *args, data=data)


def links(fleet, workers):
    for index, worker in enumerate(sorted(workers), 1):
        for side in range(2):
            nic = f"p{side}"
            digest = hashlib.sha256(f"{fleet}/{worker}/{nic}".encode()).hexdigest()
            yield worker, nic, "mr" + digest[:12], f"swp{index}{'b' if side else 'a'}"


def parallel(operation, items):
    with ThreadPoolExecutor(max_workers=4) as pool:
        return list(pool.map(operation, items))


def worker_links(attachments):
    # Both interfaces modify the same Incus instance configuration.
    return [list(group) for _, group in groupby(attachments, key=lambda link: link[0])]


def netconf(asn, router_id, ports):
    lines = [
        "frr defaults datacenter",
        "hostname mirage-tor",
        "log syslog informational",
        "service integrated-vtysh-config",
        f"router bgp {asn}",
        f" bgp router-id {router_id}",
        " no bgp ebgp-requires-policy",
        " neighbor WORKERS peer-group",
        " neighbor WORKERS remote-as external",
    ]
    lines.extend(f" neighbor {port} interface peer-group WORKERS" for port in ports)
    for family in ("ipv4 unicast", "ipv6 unicast", "l2vpn evpn"):
        lines.extend([f" address-family {family}", "  neighbor WORKERS activate"])
        if family == "ipv4 unicast":
            lines.append(f"  network {router_id}/32")
        lines.append(" exit-address-family")
    return "\n".join(lines + ["exit", "end", ""])


OWNER = "user.dsx.fleet"
ROLE = "user.dsx.role"


def objects(kind):
    return {o["name"]: o for o in json.loads(incus(*kind, "list", "--format=json"))}


def owned(obj, fleet, role=None):
    if obj and (
        obj["config"].get("user.dsx.router-fleet" if role == "mirage-tor" else OWNER)
        != fleet
        or (role and obj["config"].get(ROLE) != role)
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


def setup(cfg, fleet):
    name, image = cfg["name"], cfg["image_fingerprint"]
    # The management network supplies DNS and package access. The six fabric
    # segments have no host addresses, DHCP, NAT or external attachments.
    mgmt = "dsx" + hashlib.sha256(fleet.encode()).hexdigest()[:9]
    nets = objects(["network"])
    with open("/run/lock/dsx-mirage-incus.lock", "a") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX)
        for kind, props in [
            ("storage", ["dir"]),
            ("network", ["ipv4.address=auto", "ipv4.nat=true", "ipv6.address=none"]),
        ]:
            obj = objects([kind]).get(mgmt)
            owned(obj, fleet)
            if not obj:
                incus(kind, "create", mgmt, *props, OWNER + "=" + fleet)
    switches = list(links(fleet, cfg["workers"]))
    def prepare_segment(link):
        _, _, segment, _ = link
        obj = nets.get(segment)
        owned(obj, fleet, "mirage-link")
        if not obj:
            incus(
                "network",
                "create",
                segment,
                "ipv4.address=none",
                "ipv6.address=none",
                "bridge.mtu=9216",
                OWNER + "=" + fleet,
                ROLE + "=mirage-link",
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
    parallel(prepare_segment, switches)
    node = objects([]).get(name)
    owned(node, fleet, "mirage-tor")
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
            ROLE + "=mirage-tor",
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
printf '[Match]\\nName=eth0\\n[Network]\\nDHCP=ipv4\\n' >/etc/systemd/network/10-mirage-mgmt.network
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
        configure_link(name, port, port, segment)
        inside(name, "ip", "link", "set", "dev", port, "mtu", "9216", "up")
        # The worker receives complete Ethernet frames in its userspace datapath.
        inside(name, "ethtool", "-K", port, "tx", "off")
    parallel(configure_port, switches)
    inside(name, "ip", "address", "replace", cfg["router_id"] + "/32", "dev", "lo")
    inside(
        name,
        "sh",
        "-ec",
        """
t=$(mktemp /etc/frr/.mirage.XXXXXXXX); trap 'rm -f "$t"' EXIT
cat >"$t"; /usr/bin/vtysh -C -f "$t"
if ! cmp -s "$t" /etc/frr/frr.conf; then install -o frr -g frr -m 0640 "$t" /etc/frr/frr.conf; systemctl restart frr; else systemctl start frr; fi
""",
        data=netconf(cfg["asn"], cfg["router_id"], [x[3] for x in switches]),
    )


def configure_link(node, key, nic, segment):
    host = incus("config", "get", node, "volatile." + key + ".host_name")
    (upstream,) = json.loads(run("ip", "-j", "link", "show", "dev", host))
    (iface,) = json.loads(inside(node, "ip", "-j", "link", "show", "dev", nic))
    if (
        upstream.get("master") != segment
        or iface.get("link_index") != upstream["ifindex"]
    ):
        raise ValueError("unverified endpoint: " + node + "/" + nic)
    # A hot-plugged veth can retain the host default MTU even when the Incus
    # network specifies a jumbo MTU. Configure both ends and the actual bridge.
    if upstream["mtu"] != 9216:
        run("ip", "link", "set", host, "mtu", "9216")
    if iface["mtu"] != 9216:
        inside(node, "ip", "link", "set", nic, "mtu", "9216")
    (bridge,) = json.loads(run("ip", "-j", "link", "show", "dev", segment))
    if bridge["mtu"] != 9216:
        run("ip", "link", "set", segment, "mtu", "9216")
    return iface["address"]


def reconcile(cfg, fleet):
    nodes = objects([])
    nets = objects(["network"])
    attachments = list(links(fleet, cfg["workers"]))
    for name, nic, segment, port in attachments:
        segment_obj = nets[segment]
        owned(segment_obj, fleet, "mirage-link")
        if not all(
            instance_reference(ref, (name, cfg["name"]))
            for ref in segment_obj["used_by"]
        ):
            raise ValueError("foreign attachment on " + segment)
        owned(nodes.get(name), fleet)

    def attach_worker(group):
        worker = nodes.get(group[0][0])
        if not worker or worker["status"] != "Running":
            return False
        for name, nic, segment, port in group:
            device(name, "dsx-" + nic, nic, segment)
            mac = configure_link(name, "dsx-" + nic, nic, segment)
            inside(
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
            )
        return True

    ready = all(parallel(attach_worker, worker_links(attachments)))
    reply = json.loads(inside(cfg["name"], "vtysh", "-c", "show bgp summary json"))
    expected = {port for _, _, _, port in links(fleet, cfg["workers"])}
    established = set(expected)
    for family in ("ipv4Unicast", "l2VpnEvpn"):
        peers = reply.get(family, {}).get("peers", {})
        established &= {p for p, v in peers.items() if v["state"] == "Established"}
        ready &= set(peers) == expected
    status = {
        "ready": ready and established == expected,
        "established": len(established),
        "expected": len(expected),
    }
    print("MIRAGE_ROUTER_STATUS " + json.dumps(status))


def instance_reference(ref, allowed):
    uri = urlsplit(ref)
    return (
        not uri.scheme
        and not uri.netloc
        and not uri.fragment
        and uri.path in {"/1.0/instances/" + name for name in allowed}
        and parse_qs(uri.query, keep_blank_values=True)
        in ({}, {"project": ["default"]})
    )


def destroy(cfg, fleet):
    nodes = objects([])
    nets = objects(["network"])
    attachments = list(links(fleet, cfg["workers"]))
    router = nodes.get(cfg["name"])
    owned(router, fleet, "mirage-tor")
    for worker, nic, segment, port in attachments:
        obj = nets.get(segment)
        if not obj:
            continue
        owned(obj, fleet, "mirage-link")
        if not all(
            instance_reference(ref, (worker, cfg["name"])) for ref in obj["used_by"]
        ):
            raise ValueError("foreign attachment on " + segment)
        owned(nodes.get(worker), fleet)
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

    parallel(detach_worker, worker_links(attachments))
    if router:
        incus("delete", cfg["name"], "--force")
    parallel(lambda segment: incus("network", "delete", segment),
             [segment for _, _, segment, _ in attachments if segment in nets])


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
            incus("delete", worker, "--force")
        if table in tables:
            run("nft", "delete", "table", "ip", table)
        if root.exists():
            (root / "relay.py").unlink()
            (root / unit.name).unlink()
            root.rmdir()

    parallel(retire, removals)


if __name__ == "__main__":
    action, fleet, encoded = sys.argv[1:]
    cfg = json.loads(base64.b64decode(encoded))
    {
        "prepare": setup,
        "reconcile": reconcile,
        "destroy": destroy,
        "retire-workers": retire_workers,
    }[action](cfg, fleet)
