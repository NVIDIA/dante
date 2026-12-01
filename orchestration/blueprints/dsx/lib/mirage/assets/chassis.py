# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Provision per-machine Incus endpoints alongside the existing DPF worker."""

import base64
import concurrent.futures
import hashlib
import ipaddress
import json
import os
from pathlib import Path
import tempfile
import re
import subprocess
import sys

FLEET = "user.dsx.fleet"
ROLE = "user.dsx.role"
CHASSIS = "user.dsx.chassis"
WORKER = "user.dsx.worker"
WORKSHOP = "user.dsx.workshop"
ROLES = ("host-os", "host-bmc", "dpu-bmc")


def incus(*args, data=None):
    if args[0] == "query":
        args = ("query", args[1] + "?project=" + os.environ.get("INCUS_PROJECT", "default"))
    elif args[0] in ("storage", "network", "image"):
        args = ("--project", "default", *args)
    return subprocess.check_output(["incus", *args], input=data, text=True, timeout=300).strip()


def objects(kind=()):
    return {v["name"]: v for v in json.loads(incus(*kind, "list", "--format=json"))}


def inside(name, *cmd, data=None):
    return incus("exec", name, "--", *cmd, data=data)


def network(fleet, worker):
    return "mh" + hashlib.sha256(f"{fleet}/{worker}".encode()).hexdigest()[:12]


def tags(fleet, pair, role):
    return {FLEET: fleet, WORKSHOP: fleet, CHASSIS: pair["name"], WORKER: pair["worker"], ROLE: role}


def verify(obj, fields):
    if obj and any(obj["config"].get(k) != v for k, v in fields.items()):
        raise ValueError("foreign or mismatched Incus object: " + obj["name"])


def attach(name, key, interface, bridge, mac):
    spec = json.loads(incus("query", "/1.0/instances/" + name))["devices"].get(key)
    if not spec:
        incus("config", "device", "add", name, key, "nic", "name=" + interface, "network=" + bridge, "hwaddr=" + mac)
    elif any(spec.get(k) != v for k, v in dict(type="nic", name=interface, network=bridge).items()):
        raise ValueError("foreign device: " + name + "/" + key)
    elif spec.get("hwaddr") != mac:
        if spec.get("hwaddr"):
            raise ValueError("host PF MAC changed: " + name)
        incus("config", "device", "set", name, key, "hwaddr="+mac)


def controller_fabric(kubeconfig):
    if not kubeconfig:
        return ""
    from uuid import UUID
    path = Path(kubeconfig)
    uid = str(UUID(path.parent.name))
    if path != Path("/var/lib/dsx-mirage-management") / uid / "kubeconfig":
        raise ValueError("invalid management kubeconfig for ConnectX")
    rec = json.loads((path.parent / "state.json").read_bytes())
    if not rec.get("controller_fabric"):
        return ""
    obj = json.loads(subprocess.check_output(["incus", "query", "/1.0/instances/dsx-management?project=default"]))
    if (rec["id"] != uid or obj["config"].get("volatile.uuid") != rec["instance_id"]
            or obj["config"].get("user.dsx.management") != rec["token"] or rec["phase"] != "ready"):
        raise ValueError("management instance identity changed")
    return uid


def verify_instance(node, fields, image):
    verify(node, fields)
    if node and (node["type"] != "container" or node["config"].get("volatile.base_image") != image
                 or node["config"].get("security.privileged") == "true"):
        raise ValueError("chassis instance type, image or privilege changed: " + node["name"])


def ensure_instance(name, fields, nodes, image, management):
    if name not in nodes:
        incus("init", image, name, "--no-profiles", "--storage", management, "--network", management,
              "-c", "security.privileged=false", "-c", "security.nesting=true",
              "-c", "limits.cpu=1", "-c", "limits.memory=512MiB",
              *(a for k, v in fields.items() for a in ("-c", k+"="+v)))
    elif nodes[name]["config"].get("security.nesting") != "true":
        incus("config", "set", name, "security.nesting=true")
        if nodes[name]["status"] == "Running":
            incus("restart", name)


def boot_instance(name, local_bmc=False):
    if incus("list", name, "-c", "s", "--format=csv") != "RUNNING":
        incus("start", name)
    if local_bmc:
        # The firmware target starts networkd with its own DHCP configuration.
        # Allow its lease to arrive before publishing the backend address.
        inside(name, "sh", "-ec", """
for i in $(seq 1 40); do
    if ip -4 route show default dev eth0 | grep -q via; then exit 0; fi
    sleep 1
done
echo 'Timed out waiting for OpenBMC management DHCP' >&2
exit 1
""")
    else:
        inside(name, "sh", "-ec", BOOT)


def prepare_connectx(fleet, pairs, nodes, nets, controller=""):
    segment = "cx" + hashlib.sha256(fleet.encode()).hexdigest()[:12]
    if controller and segment not in nets:
        segment = "connectx0"
    bridge = nets.get(segment)
    settings = {FLEET: fleet, ROLE: "connectx-fabric", WORKSHOP: fleet,
                "ipv6.address": "none"}
    verify(bridge, settings)
    interfaces = {}
    allowed = set()
    for pair in pairs:
        name = pair["name"] + "-host-os"
        node = nodes.get(name)
        verify(node, tags(fleet, pair, "host-os"))
        previous = (node or {}).get("config", {})
        cidr = pair.get("connectx", "")
        if previous.get("user.dsx.connectx", cidr) != cidr:
            raise ValueError("ConnectX assignment changed; warm destroy the old fabric first: " + name)
        peer = pair.get("nvlink", {})
        if previous.get("user.dsx.nvlink-switch") and not peer:
            raise ValueError("NVLink peer removed; warm destroy the old chassis first: " + name)
        if not cidr:
            continue
        address = ipaddress.IPv4Interface(cidr)
        if (address.ip in interfaces or address.ip in (address.network.network_address, address.network.broadcast_address)
                or any(other != address.network for other in interfaces.values())):
            raise ValueError("invalid or conflicting ConnectX assignment: " + cidr)
        interfaces[address.ip] = address.network
        if node:
            project = os.environ.get("INCUS_PROJECT", "default")
            allowed.add("/1.0/instances/" + name + "?project=" + project)
            if project == "default":
                allowed.add("/1.0/instances/" + name)
        if node and node["status"] == "Running":
            for route in json.loads(inside(name, "ip", "-4", "-j", "route", "show", "table", "all")):
                if route["dst"] != "default" and route.get("dev") != "connectx0" and address.network.overlaps(
                        ipaddress.IPv4Network(route["dst"], strict=False)):
                    raise ValueError("ConnectX subnet overlaps an existing route on " + name)
    if bridge and (set(bridge["used_by"]) - allowed or bridge.get("type") != "bridge"
                   or bridge["config"].get("bridge.external_interfaces")):
        raise ValueError("unexpected ConnectX bridge or attachment: " + segment)
    if interfaces:
        subnet = next(iter(interfaces.values()))
        for obj in nets.values():
            if obj["name"] == segment:
                continue
            address = obj.get("config", {}).get("ipv4.address")
            if address and address != "none" and subnet.overlaps(ipaddress.IPv4Interface(address).network):
                raise ValueError("ConnectX subnet overlaps Incus network " + obj["name"])
    settings["ipv4.address"] = "none"
    if controller and interfaces:
        host_ip = next((a for a in subnet.hosts() if a not in interfaces), None)
        if host_ip is None:
            raise ValueError("ConnectX subnet lacks a free management address")
        for route in json.loads(subprocess.check_output(["ip", "-j", "-4", "route", "show", "table", "all"])):
            dst = route.get("dst", "default")
            if dst != "default" and route.get("dev") != segment and subnet.overlaps(ipaddress.IPv4Network(dst, strict=False)):
                raise ValueError("ConnectX subnet overlaps host route " + dst)
        links = json.loads(subprocess.check_output(["ip", "-j", "link", "show"]))
        for link in links:
            if "connectx0" in [link["ifname"], *link.get("altnames", [])] and not (bridge and link["ifname"] == segment):
                raise ValueError("host interface connectx0 already in use")
        settings.update({"ipv4.address": f"{host_ip}/{subnet.prefixlen}", "ipv4.nat": "false",
                         "ipv4.dhcp": "false", "ipv4.routing": "false", "user.dsx.controller": controller})
    if interfaces and not bridge:
        incus("network", "create", segment, *(k + "=" + v for k, v in settings.items()))
    elif bridge:
        previous = bridge["config"]
        if (controller and interfaces and previous.get("ipv4.address") == "none"
                and not previous.get("user.dsx.controller")):
            incus("network", "set", segment, *(k + "=" + v for k, v in settings.items()))
        else:
            verify(bridge, settings)
    # A live rack can keep its original Incus bridge and attached host NICs.
    if controller and interfaces and segment != "connectx0":
        link, = json.loads(subprocess.check_output(["ip", "-j", "link", "show", segment]))
        if "connectx0" not in link.get("altnames", []):
            subprocess.run(["ip", "link", "property", "add", "dev", segment, "altname", "connectx0"], check=True)
    return segment


def configure_host_fabric(fleet, pair, segment):
    name = pair["name"] + "-host-os"
    settings = {}
    if cidr := pair.get("connectx"):
        mac = pair.get("connectx_mac")
        if not mac:  # Workspaces predating the equipment port declaration.
            digest = hashlib.sha256(f"{fleet}/{name}/connectx".encode()).digest()
            mac = ":".join(f"{b:02x}" for b in b"\x02" + digest[:5])
        attach(name, "connectx", "connectx0", segment, mac)
        config = "[Match]\nName=connectx0\n[Network]\nDHCP=no\nIPv6AcceptRA=no\nLinkLocalAddressing=no\nAddress=" + cidr + "\n"
        incus("file", "push", "-", name + "/etc/systemd/network/20-mirage-connectx.network", "-p",
              "--mode", "0644", "--uid", "0", "--gid", "0", data=config)
        settings["user.dsx.connectx"] = cidr
    if peer := pair.get("nvlink"):
        incus("file", "push", "-", name + "/etc/mirage-nvlink.json", "--mode", "0644", "--uid", "0", "--gid", "0",
              data=json.dumps(peer, indent=2) + "\n")
        settings.update({"user.dsx.nvlink-switch": peer["switch"], "user.dsx.nvlink-bmc": peer["bmc"],
                         "user.dsx.nvlink-nvos": peer["nvos"]})
    if settings:
        incus("config", "set", name, *(k + "=" + v for k, v in settings.items()))


def activate_connectx(name, cidr):
    # The minimal workshop image has networkd but may omit the D-Bus daemon.
    # The .network file owns the next boot; apply just this NIC for a hot plug.
    inside(name, "ip", "link", "set", "dev", "connectx0", "up")
    inside(name, "ip", "-4", "address", "replace", cidr, "dev", "connectx0")


def route_host_boot(bridge, nic, provisioning):
    # Before DPF starts the DPU dataplane, the isolated host PF still needs
    # its modeled gateway for PXE and Scout. Route its /32 back over the
    # chassis link and answer ARP for that gateway, preserving the PF source.
    assignment = nic["assignment"]
    if assignment["type"] != "static":
        return
    address = ipaddress.IPv4Address(assignment["address"])
    gateway = ipaddress.IPv4Address(provisioning["admin_gateway"])
    prefix = f"{address}/32"
    routes = json.loads(subprocess.check_output(["ip", "-j", "-4", "route", "show", "table", "all", "exact", prefix]))
    if any(r.get("dev") != bridge or r.get("type", "unicast") != "unicast" or r.get("gateway") for r in routes):
        raise ValueError("host boot address already routed elsewhere: " + prefix)
    if Path(f"/proc/sys/net/ipv4/conf/{bridge}/forwarding").read_text().strip() != "1":
        raise ValueError("IPv4 forwarding is disabled on chassis link " + bridge)
    if not routes:
        subprocess.run(["ip", "-4", "route", "add", prefix, "dev", bridge], check=True)
    subprocess.run(["ip", "-4", "neigh", "replace", "proxy", str(gateway), "dev", bridge], check=True)


BOOT = r"""
for i in $(seq 1 40); do test -S /run/systemd/private && break; sleep 1; done
install -d /etc/systemd/network
printf '[Match]\nName=eth0\n[Network]\nDHCP=ipv4\n' > /etc/systemd/network/10-mirage-mgmt.network
systemctl unmask systemd-networkd
systemctl enable --now systemd-networkd >/dev/null
if ! ip -4 route show default dev eth0 | grep -q via; then systemctl restart systemd-networkd; fi
for i in $(seq 1 40); do ip -4 route show default dev eth0 | grep -q via && break; sleep 1; done
gateway=$(ip -4 route show default dev eth0 | awk 'NR==1 {print $3}')
test -n "$gateway"
printf 'nameserver %s\n' "$gateway" >/etc/resolv.conf
for unit in kubelet.service containerd.service; do
    if systemctl cat "$unit" >/dev/null 2>&1; then systemctl disable --now "$unit" >/dev/null; fi
done
"""

# Keep management as the ordinary default. A reply sourced from the tenant
# lease uses its own gateway when the main table has no more-specific route.
TENANT_ROUTING = r"""
install -d /etc/systemd/network /usr/local/lib/dsx
if ! test -x /usr/sbin/ethtool; then
    apt-get -qq update >&2
    DEBIAN_FRONTEND=noninteractive apt-get -qy install --no-install-recommends ethtool >&2
fi
cat > /etc/systemd/network/20-mirage-tenant.network <<'NETWORK'
[Match]
Name=tenant0
[Network]
DHCP=ipv4
[DHCPv4]
RouteMetric=2048
UseDNS=false
[Route]
Gateway=_dhcp4
GatewayOnLink=yes
Table=2048
[RoutingPolicyRule]
Family=ipv4
Table=254
Priority=12000
SuppressPrefixLength=0
NETWORK
cat > /usr/local/lib/dsx/tenant-source-rule <<'RULE'
#!/bin/sh
set -eu
lease=/run/systemd/netif/leases/$(cat /sys/class/net/tenant0/ifindex)
address=
if test -r "$lease"; then address=$(sed -n 's/^ADDRESS=//p' "$lease"); fi
existing=$(ip -4 -o rule show pref 12001 table 2048 | awk '$2 == "from" {print $3}')
installed=false
for source in $existing; do
    if test "$source" = "$address"; then
        installed=true
    else
        ip -4 rule del pref 12001 from "$source" table 2048
    fi
done
if test -n "$address" && ! "$installed"; then ip -4 rule add pref 12001 from "$address/32" table 2048; fi
RULE
chmod 0755 /usr/local/lib/dsx/tenant-source-rule
cat > /etc/systemd/system/mirage-tenant-routing.service <<'SERVICE'
[Service]
Type=oneshot
# The userspace OVS datapath needs completed TCP checksums on the tenant link.
ExecStartPre=/usr/sbin/ethtool -K tenant0 tx off
ExecStart=/usr/local/lib/dsx/tenant-source-rule
SERVICE
cat > /etc/systemd/system/mirage-tenant-routing.path <<'WATCH'
[Path]
PathChanged=/run/systemd/netif/leases
[Install]
WantedBy=multi-user.target
WATCH
systemctl daemon-reload
systemctl enable --now mirage-tenant-routing.path
systemctl restart systemd-networkd
systemctl start mirage-tenant-routing.service
"""

HOST = TENANT_ROUTING + r"""
if ! test -x /usr/sbin/sshd; then
    apt-get -qq update >&2
    DEBIAN_FRONTEND=noninteractive apt-get -qy install --no-install-recommends openssh-server >&2
fi
id workshop >/dev/null 2>&1 || useradd -m -s /bin/bash workshop
install -d -m 0755 /etc/ssh/authorized_keys
printf '%s\n' "$1" > /etc/ssh/authorized_keys/workshop
chmod 0644 /etc/ssh/authorized_keys/workshop
install -d /etc/ssh/sshd_config.d
printf 'AuthorizedKeysFile /etc/ssh/authorized_keys/%%u\nPasswordAuthentication no\nKbdInteractiveAuthentication no\nPermitRootLogin no\nAllowUsers workshop\n' > /etc/ssh/sshd_config.d/00-mirage.conf
ssh-keygen -A
install -d /run/sshd
/usr/sbin/sshd -t
systemctl enable --now ssh
systemctl reload ssh
"""

BMC_DNS = r"""
case "$(readlink -f /etc/resolv.conf)" in
    /run/systemd/resolve/*)
        # DHCP renewals regenerate the stub. Route service lookups through cluster DNS.
        install -d /etc/systemd/resolved.conf.d
        printf '[Resolve]\nDNS=%s\nDomains=~cluster.local\n' "$1" >/etc/systemd/resolved.conf.d/mirage-cluster.conf
        systemctl restart systemd-resolved
        ;;
    *) printf 'nameserver %s\n' "$1" >/etc/resolv.conf ;;
esac
"""

BMC = BMC_DNS + r"""
# One raw TLS hop for Mirage's upstream and a conventional HTTPS endpoint for workshop clients.
upstream=$2 bmc=$3
shift 3
for port in 443 "$@"; do
    target="$upstream:$port"
    if test "$port" = 443; then target="$bmc:443"; fi
    base="/etc/systemd/system/mirage-redfish-$port"
    printf '[Socket]\nListenStream=%s\n[Install]\nWantedBy=sockets.target\n' "$port" > "$base.socket"
    printf '[Service]\nExecStart=/lib/systemd/systemd-socket-proxyd %s\nDynamicUser=yes\nNoNewPrivileges=yes\n' "$target" > "$base.service"
done
systemctl daemon-reload
for port in 443 "$@"; do
    systemctl enable --now "mirage-redfish-$port.socket"
    if systemctl is-active --quiet "mirage-redfish-$port.service"; then systemctl restart "mirage-redfish-$port.service"; fi
done
# Remove listeners retired by an observed simulator port change.
for unit in /etc/systemd/system/mirage-redfish-*.socket; do
    port=${unit##*/mirage-redfish-}
    port=${port%.socket}
    case " 443 $* " in *" $port "*) continue ;; esac
    base=mirage-redfish-$port
    systemctl disable --now "$base.socket"
    systemctl stop "$base.service"
    rm -f "$unit" "/etc/systemd/system/$base.service"
done
systemctl daemon-reload
"""


def initialize_factory_account(name, user, password):
    # All reusable local BMC images start with locked accounts. Never overwrite
    # the password after NICo rotates it, including after a provisioning retry.
    if not re.fullmatch(r"[a-z_][a-z0-9_-]{0,30}", user) or not password or any(c in password for c in "\r\n\x00"):
        raise ValueError("invalid factory BMC account")
    inside(name, "sh", "-ec", r'''
set -eu
user=$1
dir=/var/lib/mirage
umask 077
mkdir -p "$dir"
if test -f "$dir/factory-account"; then
    test "$(cat "$dir/factory-account")" = "$user"
    exit
fi
if ! id "$user" >/dev/null 2>&1; then
    useradd -M -G web,redfish,priv-admin -s /sbin/nologin "$user"
fi
if awk -F: -v user="$user" '$1 == user && $2 ~ /^[!*]/ {locked=1} END {exit !locked}' /etc/shadow; then
    printf '%s\n' "$user" > "$dir/factory-pending"
    chpasswd
elif ! test -f "$dir/factory-pending" || test "$(cat "$dir/factory-pending")" != "$user"; then
    exit 1
fi
printf '%s\n' "$user" > "$dir/factory-complete"
mv "$dir/factory-complete" "$dir/factory-account"
''', "bootstrap-bmc", user, data=user + ":" + password + "\n")


def rust_bmc_profile(pair):
    """Bind the paired Host and DPU BMCs to the same Stratum hardware record."""
    host = pair["host"]["hardware"]
    dpu = pair["dpu"]["hardware"]
    if host["type"] != "gb200-compute-tray" or dpu["type"] != "bluefield-dpu":
        raise ValueError("unsupported Rust BMC hardware profile for " + host["label"])
    attached = [a["equipment"] for a in host["attachments"] if a["kind"] == "pcie_card"]
    if attached != [dpu["label"]]:
        raise ValueError("expected one matching DPU attachment for " + host["label"])

    def serial(device):
        value, = [i["serial_number"] for i in device["hardware_identity"] if i["kind"] == "system"]
        if not value:
            raise ValueError("missing system serial for " + device["label"])
        return value

    def mac(device, name):
        value, = [n["mac"] for n in device["management_interfaces"] if n["id"] == name]
        if not re.fullmatch(r"(?:[0-9a-f]{2}:){5}[0-9a-f]{2}", value.lower()):
            raise ValueError("invalid " + name + " MAC for " + device["label"])
        return value.lower()

    boot, = [b["interface"]["id"] for b in host["boot_options"]
             if b["interface"]["equipment"] == dpu["label"]]
    profile = {"host_serial": serial(host), "host_bmc_mac": mac(host, "bmc"),
               "dpu_serial": serial(dpu), "dpu_bmc_mac": mac(dpu, "bmc"),
               "host_pf_mac": mac(dpu, boot), "dpu_oob_mac": mac(dpu, "host")}
    if profile["host_pf_mac"] != pair["host_pf_mac"]:
        raise ValueError("host PF differs from Stratum boot interface")
    return profile


def start_rust_bmc(name, address, profile):
    # The reusable role image contains no site private key. Generate one for
    # this endpoint and retain it on retries.
    inside(name, "sh", "-ec", r"""
set -eu
umask 077
cd /etc/mirage
if ! test -s bmc-tls/tls.key || ! test -s bmc-tls/tls.crt; then
  tmp=$(mktemp -d)
  trap 'rm -rf "$tmp"' EXIT
  openssl req -x509 -newkey rsa:2048 -nodes -days 365 -subj "/CN=$1" \
      -addext "subjectAltName=IP:$1" -keyout "$tmp/tls.key" -out "$tmp/tls.crt" 2>/dev/null
  install -m 0600 "$tmp/tls.key" bmc-tls/tls.key
  install -m 0644 "$tmp/tls.crt" bmc-tls/tls.crt
fi
cat > bmc-inventory.new
if test -e bmc-inventory.json; then cmp -s bmc-inventory.new bmc-inventory.json; fi
mv bmc-inventory.new bmc-inventory.json
systemctl start bmc-mock.service
systemctl is-active --quiet bmc-mock.service
""", "start-bmc", address, data=json.dumps(dict(profile, factory_user=os.environ["MIRAGE_BMC_USER"],
                                                factory_password=os.environ["MIRAGE_BMC_PASSWORD"]), sort_keys=True))


def start_switch_nvos(item):
    name = item["name"]
    profile = dict(name=name, serial=item["bmc"]["serial"], mac=item["nvos_mac"],
                   address=item["nvos"], version=item["nvos_version"])
    auth = {f"INFRASIM_NVOS_{role}_{field}": os.environ[variable]
            for role in ("ADMIN", "HOST")
            for field, variable in (("USERNAME", "MIRAGE_NVOS_USER"), ("PASSWORD", "MIRAGE_NVOS_PASSWORD"))}
    for filename, content in (("nvos.json", json.dumps(profile, sort_keys=True)),
                              ("nvos-account", "".join(f"{key}={json.dumps(value, ensure_ascii=False)}\n"
                                                       for key, value in sorted(auth.items())))):
        inside(name, "sh", "-ec", r'''
set -eu
umask 077
cd /etc/mirage
tmp=$(mktemp)
trap 'rm -f "$tmp"' EXIT
cat > "$tmp"
if test -e "$1"; then cmp -s "$tmp" "$1"; else install -m 0600 "$tmp" "$1"; fi
''', "install-nvos-config", filename, data=content)
    inside(name, "sh", "-ec", r'''
set -eu
umask 077
cd /etc/mirage/nvos-tls
if ! test -s tls.key || ! test -s tls.crt; then
  tmp=$(mktemp -d)
  trap 'rm -rf "$tmp"' EXIT
  openssl req -x509 -newkey rsa:2048 -nodes -days 365 -subj "/CN=$1" \
      -addext "subjectAltName=IP:$1" -keyout "$tmp/tls.key" -out "$tmp/tls.crt" 2>/dev/null
  install -m 0600 "$tmp/tls.key" tls.key
  install -m 0644 "$tmp/tls.crt" tls.crt
fi
systemctl start mirage-nvos.service
for port in 8443 22 9370; do
  timeout 30 sh -ec 'until ss -Hltn "sport = :$1" | grep -q .; do sleep 1; done' readiness "$port"
done
systemctl is-active --quiet mirage-nvos.service
''', "start-nvos", item["nvos"])


def configure_relay(cfg, name, bmc, extra_ports=(), *, role=None, nvos=None):
    if not bmc.get("image"):
        inside(name, "sh", "-ec", BMC, "relay", cfg["dns"], cfg["upstream"], bmc["address"],
               str(bmc["port"]), *map(str, extra_ports))
    iface, = json.loads(inside(name, "ip", "-4", "-j", "addr", "show", "eth0"))
    addr, = [a["local"] for a in iface["addr_info"] if a["scope"] == "global"]
    # Keep the published route stable across DHCP renewals.
    incus("config", "device", "set", name, "eth0", "ipv4.address="+addr)
    if bmc.get("rust_redfish"):
        start_rust_bmc(name, bmc["address"], bmc["profile"])
        return addr
    if bmc.get("local_redfish"):
        initialize_factory_account(name, os.environ["MIRAGE_BMC_USER"], os.environ["MIRAGE_BMC_PASSWORD"])
        inside(name, "systemctl", "start", "mirage-bmc-inventory.service", "bmcweb.socket", "bmcweb.service")
        for unit in ("mirage-bmc-inventory.service", "bmcweb.service"):
            inside(name, "systemctl", "is-active", "--quiet", unit)
        return addr
    if bmc.get("image"):
        protocols = [("redfish", bmc["address"], 443, bmc["port"])]
        if extra_ports:
            protocols.extend((proto, nvos, port, mapped) for (proto, port), mapped in
                             zip((("nvue", 443), ("ssh", 22), ("nmxc", 9370)), extra_ports, strict=True))
        routes = {proto: {"listen": {"address": addr, "port": mapped},
                          "device": {"address": public, "port": port},
                          "backend": {"address": bmc["backend_ip"], "port": mapped}}
                  for proto, public, port, mapped in protocols}
        inside(name, "/usr/local/sbin/mirage-configure-endpoint", data=json.dumps({"role": role, "endpoints": routes}))
    return addr


def role_image(role, pair, image, host_image=None):
    if role == "host-os":
        return host_image or image
    return pair["host" if role == "host-bmc" else "dpu"].get("image") or image


def prepare_provisioning(fleet, pairs, nets):
    network = pairs[0]["provisioning"]
    if any(p.get("provisioning") != network for p in pairs):
        raise ValueError("expected one DPU provisioning network per fleet")
    name = "mp" + hashlib.sha256(fleet.encode()).hexdigest()[:9]
    relay = ipaddress.IPv4Interface(network["underlay"])
    target = ipaddress.IPv4Address(network["dhcp"])
    settings = {FLEET: fleet, ROLE: "dpu-provisioning", "ipv4.address": str(relay),
                "ipv4.nat": "false", "ipv4.dhcp": "false", "ipv6.address": "none",
                "raw.dnsmasq": f"dhcp-relay={relay.ip},{target}"}
    if name in nets:
        verify(nets[name], settings)
    else:
        for entry in json.loads(subprocess.check_output(["ip", "-j", "-4", "route", "show", "table", "all"])):
            dest = entry.get("dst", "default")
            if dest != "default" and relay.network.overlaps(ipaddress.IPv4Network(dest, strict=False)):
                raise ValueError("DPU provisioning prefix overlaps host route " + dest)
        incus("network", "create", name, *(key + "=" + value for key, value in settings.items()))
    return name


def prepare_dpu_worker(fleet, pair, image, nodes, management, provisioning_bridge=None):
    name = pair["worker"]
    hardware = pair["dpu"]["hardware"]
    if name not in nodes:
        fields = tags(fleet, pair, "dpu-os")
        incus("init", image, name, "--no-profiles", "--storage", management, "--network", management,
              "-c", "security.privileged=false", "-c", "security.nesting=true",
              "-c", "security.syscalls.intercept.mknod=true", "-c", "security.syscalls.intercept.setxattr=true",
              "-c", "limits.memory=10GiB", "-c", "limits.cpu=4",
              *(a for k, v in fields.items() for a in ("-c", k+"="+v)))
    if provisioning_bridge:
        boot, = [b for b in hardware["boot_options"] if b["interface"]["equipment"] == hardware["label"]]
        nic, = [n for n in hardware["management_interfaces"] if n["id"] == boot["interface"]["id"]]
        digest = install_hardware(os.environ["INCUS_PROJECT"], name, "dpu-os", hardware, nic, pair["provisioning"])
        attach(name, "nico-boot", "prov0", provisioning_bridge, nic["mac"])
    else:
        digest = install_hardware(os.environ["INCUS_PROJECT"], name, "dpu-os", hardware)
    # The join helper can run concurrently. Publish readiness only after the
    # hardware mounts and management link are in place, before its first start.
    if incus("config", "device", "get", name, "eth0", "name") != "oob_net0":
        if incus("list", name, "-c", "s", "--format=csv") != "STOPPED":
            raise ValueError("unexpected management link on running DPU " + name)
        incus("config", "device", "set", name, "eth0", "name=oob_net0")
    incus("config", "set", name, "user.dsx.hardware-sha256=" + digest)
    # Direct discovery begins with the modeled boot MAC asking NICo for DHCP.
    # Start only after publishing both the hardware mounts and link identity.
    if provisioning_bridge and incus("list", name, "-c", "s", "--format=csv") == "STOPPED":
        incus("start", name)


def rack_tags(fleet, item):
    fields = {FLEET: fleet, WORKSHOP: fleet, ROLE: item["role"], "user.dsx.equipment": item["name"],
              "user.dsx.rack": item["rack"], "user.dsx.bmc": item["bmc"]["address"],
              "user.dsx.serial": item["bmc"]["serial"]}
    if item.get("nvos"):
        fields["user.dsx.nvos"] = item["nvos"]
    return fields


def validate_rack_devices(fleet, items, nodes, names, image):
    for item in items:
        name, role = item["name"], item["role"]
        if (not re.fullmatch(r"[a-z][a-z0-9-]{0,61}[a-z0-9]|[a-z]", name) or name in names
                or role not in ("nvlink-switch-tray", "power-shelf") or not item["bmc"]["serial"]):
            raise ValueError("invalid or duplicate rack device: " + name)
        names.add(name)
        ipaddress.IPv4Address(item["bmc"]["address"])
        extra = item.get("nvos_ports", [])
        if role == "nvlink-switch-tray":
            ipaddress.IPv4Address(item["nvos"])
            if len(extra) != 3:
                raise ValueError("expected three NVOS listeners on " + name)
        elif extra or item.get("nvos"):
            raise ValueError("unexpected shelf NVOS configuration on " + name)
        bmc = item["bmc"]
        if bmc.get("rust_redfish"):
            mac_pattern = r"(?:[0-9a-f]{2}:){5}[0-9a-f]{2}"
            if not re.fullmatch(mac_pattern, bmc.get("mac", "")):
                raise ValueError("native rack endpoint requires its modeled BMC MAC: " + name)
            if role == "nvlink-switch-tray" and (
                    not re.fullmatch(mac_pattern, item.get("nvos_mac", "")) or item["nvos_mac"] == bmc["mac"] or
                    not re.fullmatch(r"[0-9.]+", item.get("nvos_version", ""))):
                raise ValueError("native switch requires a separate modeled NVOS MAC and version: " + name)
        ports = [item["bmc"]["port"], *extra]
        if len(set(ports)) != len(ports) or any(not 1024 <= p <= 65535 for p in ports):
            raise ValueError("invalid rack device listeners on " + name)
        verify_instance(nodes.get(name), rack_tags(fleet, item), item["bmc"].get("image") or image)


def setup_rack_device(cfg, fleet, item, nodes, management):
    name = item["name"]
    ensure_instance(name, rack_tags(fleet, item), nodes, item["bmc"].get("image") or cfg["image_fingerprint"], management)
    if item["bmc"].get("image") and (hardware := item["bmc"].get("hardware")):
        install_hardware(os.environ["INCUS_PROJECT"], name, item["role"], hardware)
    boot_instance(name)
    bmc = item["bmc"]
    if bmc.get("rust_redfish"):
        if item["role"] == "nvlink-switch-tray":
            profile = dict(switch_serial=bmc["serial"], switch_bmc_mac=bmc["mac"], switch_nvos_mac=item["nvos_mac"])
        else:
            profile = dict(shelf_serial=bmc["serial"], shelf_bmc_mac=bmc["mac"])
        bmc = dict(bmc, profile=profile)
    addr = configure_relay(cfg, name, bmc, item.get("nvos_ports", []),
                           role=item["role"], nvos=item.get("nvos"))
    if bmc.get("rust_redfish") and item["role"] == "nvlink-switch-tray":
        start_switch_nvos(item)
    return {item["bmc"]["address"]: addr}


def disable_legacy_power(fleet, rails):
    # A retained timer may still apply receipts from the previous fleet runtime.
    unit = "dsx-chassis-power-" + fleet
    units = Path("/etc/systemd/system")
    if not (units / (unit + ".timer")).exists():
        return
    for suffix in (".timer", ".service"):
        path = units / (unit + suffix)
        if path.is_symlink() or not path.read_text().startswith("# Mirage chassis power: " + fleet + "\n"):
            raise ValueError("foreign chassis power file: " + str(path))
    settings = Path("/var/lib/dsx/chassis-power") / fleet / "config.json"
    if rails and settings.is_file() and not settings.is_symlink():
        current = json.loads(settings.read_bytes())
        if (current.get("fleet") == fleet and current.get("project") == os.environ.get("INCUS_PROJECT", "default")
                and current.get("rails") == rails and current.get("targets") == {}):
            # An in-flight NICo reboot still relies on the current power timer.
            return
    subprocess.run(["systemctl", "disable", "--now", unit + ".timer"], check=True)
    subprocess.run(["systemctl", "stop", unit + ".service"], check=True)


def install_power(cfg, fleet):
    root = Path("/var/lib/dsx/chassis-power") / fleet
    unit = "dsx-chassis-power-" + fleet
    units = Path("/etc/systemd/system")
    marker = "# Mirage chassis power: " + fleet + "\n"
    root.mkdir(mode=0o700, parents=True, exist_ok=True)
    if root.is_symlink() or root.stat().st_uid != 0 or root.stat().st_mode & 0o077:
        raise ValueError("unsafe chassis power directory")
    settings_path = root / "config.json"
    if settings_path.exists() and (settings_path.is_symlink() or json.loads(settings_path.read_bytes()).get("fleet") != fleet):
        raise ValueError("foreign chassis power configuration")
    targets = {}
    rails = {}
    for pair in cfg["pairs"]:
        if pair["host"].get("rust_redfish") and pair["dpu"].get("rust_redfish") and cfg.get("dpu_os_image"):
            rails[pair["name"]] = pair["worker"]
        for role, device, name in (("host-os", pair["host"], pair["name"]+"-host-os"),
                                   ("dpu-os", pair["dpu"], pair["worker"])):
            if device.get("rust_redfish"):
                continue
            targets[device["address"]] = [name, device["serial"], role, pair["name"]]
    settings = dict(targets=targets, rails=rails, fleet=fleet, namespace=cfg["namespace"], project=os.environ.get("INCUS_PROJECT", "default"))
    if cfg.get("management_kubeconfig"):
        settings["management_kubeconfig"] = cfg["management_kubeconfig"]
    service = (marker + "[Service]\nType=oneshot\nExecStart=/usr/bin/python3 " + str(root/"power.py") + " "
               + str(root/"config.json") + "\n")
    timer = (marker + "[Timer]\nOnActiveSec=2s\nOnUnitInactiveSec=4s\nAccuracySec=1s\n"
             "[Install]\nWantedBy=timers.target\n")
    for path, content in ((units/(unit+".service"), service), (units/(unit+".timer"), timer),
                          (root/"power.py", cfg["power_script"]), (root/"config.json", json.dumps(settings))):
        if path.is_symlink() or (path.exists() and path.parent == units and not path.read_text().startswith(marker)):
            raise ValueError("foreign chassis power file: "+str(path))
        if path.exists() and path.read_text() == content:
            continue
        with tempfile.NamedTemporaryFile(mode="w", dir=path.parent, delete=False) as out:
            out.write(content)
        os.replace(out.name, path)
    subprocess.run(["systemctl","daemon-reload"],check=True)
    subprocess.run(["systemctl","enable","--now",unit+".timer"],check=True)


def provision(cfg, fleet):
    pairs = cfg["pairs"]
    nodes, nets = objects(), objects(["network"])
    image = cfg["image_fingerprint"]
    worker_image = cfg.get("dpu_os_image")
    if worker_image:
        matches = json.loads(incus("image", "list", worker_image, "--format=json"))
        if not any(item["fingerprint"] == worker_image and item["type"] == "container"
                   and item["architecture"] == "aarch64" and item["properties"].get("dsx.role") == "dpu-os"
                   for item in matches):
            raise ValueError("selected DPU OS image is missing or has the wrong role")
    management = "dsx" + hashlib.sha256(fleet.encode()).hexdigest()[:9]
    for obj in (nets.get(management), objects(["storage"]).get(management)):
        if not obj:
            raise ValueError("prepare the fleet management bridge and storage pool first")
        verify(obj, {FLEET: fleet})
    names = set()
    for pair in pairs:
        worker, name = pair["worker"], pair["name"]
        if not re.fullmatch(r"[a-z][a-z0-9-]{0,52}[a-z0-9]", name) or worker in names or name in names:
            raise ValueError("invalid or duplicate chassis identity")
        names.update((worker, name))
        if not re.fullmatch(r"(?:[0-9a-f]{2}:){5}[0-9a-f]{2}", pair["host_pf_mac"]):
            raise ValueError("invalid host PF MAC")
        verify(nodes.get(worker), {FLEET: fleet})
        if worker_image:
            verify_instance(nodes.get(worker), tags(fleet, pair, "dpu-os"), worker_image)
            if not pair["dpu"].get("hardware"):
                raise ValueError("DPU OS requires live hardware for " + worker)
        verify(nets.get(network(fleet, worker)), tags(fleet, pair, "host-link"))
        for role in ROLES:
            node = nodes.get(name + "-" + role)
            names.add(name + "-" + role)
            verify_instance(node, tags(fleet, pair, role), role_image(role, pair, image, cfg.get("host_os_image")))
        for bmc in (pair["host"], pair["dpu"]):
            ipaddress.IPv4Address(bmc["address"])
            if not 1024 <= bmc["port"] <= 65535:
                raise ValueError("invalid simulator device port")
    rack_devices = cfg.get("rack_devices") or []
    validate_rack_devices(fleet, rack_devices, nodes, names, image)
    ipaddress.IPv4Address(cfg["dns"])
    if not re.fullmatch(r"[a-z0-9-]+\.[a-z0-9-]+\.svc\.cluster\.local", cfg["upstream"]):
        raise ValueError("expected fleet simulator Service DNS name")

    native = [device for pair in pairs for device in (pair["host"], pair["dpu"]) if device.get("rust_redfish")]
    load_stratum_firmware(cfg, native)
    for pair in pairs:
        for role in ("host", "dpu"):
            device = pair[role]
            if device.get("rust_redfish"):
                device["profile"] = dict(rust_bmc_profile(pair), firmware=device["hardware"]["firmware"],
                                         dpu_firmware=pair["dpu"]["hardware"].get("firmware", {}))

    direct_power = all(p["host"].get("rust_redfish") and p["dpu"].get("rust_redfish") for p in pairs)
    if direct_power:
        disable_legacy_power(fleet, {p["name"]: p["worker"] for p in pairs} if worker_image else {})
    segment = prepare_connectx(fleet, pairs, nodes, nets, controller_fabric(cfg.get("management_kubeconfig")))
    provisioning = prepare_provisioning(fleet, pairs, nets) if worker_image and pairs and pairs[0].get("provisioning") else None
    tpm_helper = None
    if direct_power and cfg.get("host_os_image"):
        directory = Path("/run/dsx-mirage")
        directory.mkdir(mode=0o700, exist_ok=True)
        if directory.is_symlink() or directory.stat().st_uid != 0 or directory.stat().st_mode & 0o077:
            raise ValueError("unsafe Mirage runtime directory")
        tpm_helper = directory / "host_tpm.py"
        with tempfile.NamedTemporaryFile(mode="w", dir=directory, delete=False) as out:
            out.write(cfg["host_tpm_script"])
        os.replace(out.name, tpm_helper)
        # Incus runs the measured-launch hook on ordinary guest restarts as
        # well. Keep it in host-owned persistent storage with the reviewed policy.
        boot = Path("/var/lib/swtpm/mirage/boot")
        boot.mkdir(mode=0o700, parents=True, exist_ok=True)
        if boot.is_symlink() or boot.stat().st_uid != 0 or boot.stat().st_mode & 0o077:
            raise ValueError("unsafe Mirage measured-launch directory")
        with tempfile.NamedTemporaryFile(mode="w", dir=boot, delete=False) as out:
            out.write(cfg["host_boot_script"])
            os.fchmod(out.fileno(), 0o700)
        os.replace(out.name, boot / "host_boot.py")

    def setup(pair):
        if worker_image:
            prepare_dpu_worker(fleet, pair, worker_image, nodes, management, provisioning)
        bridge = network(fleet, pair["worker"])
        if bridge not in nets:
            incus("network", "create", bridge, "ipv4.address=none", "ipv6.address=none", "bridge.mtu=9216",
                  *(k+"="+v for k, v in tags(fleet, pair, "host-link").items()))
        relays = {}
        for role in ROLES:
            name = pair["name"] + "-" + role
            ensure_instance(name, tags(fleet, pair, role), nodes, role_image(role, pair, image, cfg.get("host_os_image")), management)
            device = pair["dpu" if role == "dpu-bmc" else "host"]
            use_hardware = cfg.get("host_os_image") if role == "host-os" else device.get("image")
            if use_hardware and (hardware := device.get("hardware")):
                nic = None
                if role == "host-os":
                    _, _, nic = resolve_chassis([hardware, pair["dpu"]["hardware"]], pair["name"])
                    if nic["mac"] != pair["host_pf_mac"]:
                        raise ValueError("host PF differs from live boot interface")
                    if pair.get("provisioning"):
                        route_host_boot(bridge, nic, pair["provisioning"])
                install_hardware(os.environ["INCUS_PROJECT"], name, role, hardware, nic,
                                 pair.get("provisioning") if role == "host-os" else None)
            if role == "host-os":
                if tpm_helper:
                    subprocess.run(["python3", str(tpm_helper), "ensure", os.environ["INCUS_PROJECT"],
                                    name, fleet], check=True)
                    if cfg.get("attest_host_scouts"):
                        subprocess.run([str(boot / "host_boot.py"), "bind", os.environ["INCUS_PROJECT"],
                                        name, fleet, cfg["host_os_image"]], check=True)
                configure_host_fabric(fleet, pair, segment)
                attach(name, "tenant", "tenant0", bridge, pair["host_pf_mac"])
            if (role == "host-os" and name in nodes and nodes[name]["status"] == "Stopped"
                    and nodes[name]["config"].get("user.dsx.power-receipt")):
                # A successful Redfish shutdown owns the power state on replay.
                # Update the operator key offline without starting the OS.
                incus("file", "push", "-", name+"/etc/ssh/authorized_keys/workshop", "--mode", "0644",
                      "--uid", "0", "--gid", "0", data=cfg["public_key"]+"\n")
                continue
            boot_instance(name, local_bmc=role != "host-os" and device.get("local_redfish"))
            if role == "host-os":
                inside(name, "sh", "-ec", HOST, "host", cfg["public_key"])
                inside(name, "ip", "link", "set", "tenant0", "up")
                if cidr := pair.get("connectx"):
                    activate_connectx(name, cidr)
            else:
                device = pair["host" if role == "host-bmc" else "dpu"]
                relays[device["address"]] = configure_relay(cfg, name, device, role=role)
        return relays

    with concurrent.futures.ThreadPoolExecutor(max_workers=4) as pool:
        jobs = [pool.submit(setup, pair) for pair in pairs]
        jobs.extend(pool.submit(setup_rack_device, cfg, fleet, item, nodes, management) for item in rack_devices)
        result = {k: v for job in jobs for k, v in job.result().items()}
    if not direct_power or (pairs and worker_image):
        install_power(cfg, fleet)
    print("MIRAGE_CHASSIS " + json.dumps(result))


if __name__ == "__main__":
    fleet, encoded = sys.argv[1:]
    provision(json.loads(base64.b64decode(encoded)), fleet)
