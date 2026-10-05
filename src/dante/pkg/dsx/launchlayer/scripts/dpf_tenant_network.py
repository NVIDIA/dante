#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Opt-in services gateway for the owned modeled-DPF reference topology."""
import copy
import fcntl
import ipaddress
import json
import os
from pathlib import Path
import shlex
import subprocess
import tempfile
import tomllib

TOR = "nico-local-dpf-tor"
ADMIN = "nico-local-dpf-admin"
MAC = "52:54:00:30:00:fe"
PXE_KEY = "nico-system/deployment/nico-pxe"
DEFAULT_PREFIX = "7.243.100.0/25"
INIT = "dante-dpf-tenant-routes"


def site_prefix(c):
    value = c.get("site_prefix") or DEFAULT_PREFIX
    network = ipaddress.IPv4Network(value, strict=True)
    if str(network) != value or network.prefixlen == 0:
        raise ValueError("site_prefix must be a canonical IPv4 network CIDR with a nonzero prefix length")
    return value


def previous_prefix(recorded, identity):
    """Only the prefix may migrate; all recorded owner/network/image fields match."""
    if recorded is None:
        return identity["site_prefix"]
    old = dict(recorded)
    prefix = site_prefix(old)
    old["site_prefix"] = identity["site_prefix"]
    if old != identity:
        raise ValueError("gateway identity/configuration changed; explicit teardown is required")
    return prefix


def run(*args):
    return subprocess.run(args, check=True, text=True, stdout=subprocess.PIPE).stdout


def kube(*args):
    return run("microk8s", "kubectl", *args)


def obj(*args):
    return json.loads(kube(*args, "-o", "json"))


def atomic(path, value):
    if path.is_symlink():
        raise ValueError("refusing symlink: " + str(path))
    fd, temporary = tempfile.mkstemp(prefix=".gateway-", dir=path.parent)
    try:
        with os.fdopen(fd, "w") as stream:
            stream.write(value)
        os.chmod(temporary, 0o600)
        os.replace(temporary, path)
    finally:
        if os.path.exists(temporary):
            os.unlink(temporary)


def network_id(record):
    return record["network"]["id"] if isinstance(record.get("network"), dict) else record["network_id"]


def validate_machine(machine, admin_id):
    if machine.get("name") != TOR or machine.get("stack") != "nico-local-dpf":
        raise ValueError("ToR is not owned by the modeled-DPF stack")
    expected = {f"nico-local-dpf-uplink-{n}{suffix}" for suffix in ("", "b") for n in range(1, 4)}
    if not expected.issubset({nic.get("network_name") for nic in machine.get("nics", [])}):
        raise ValueError("ToR is missing a native DPU uplink")
    admin = [nic for nic in machine["nics"] if nic.get("network_name") == ADMIN]
    if len(admin) != 1 or admin[0].get("mac", "").lower() != MAC or admin[0].get("network_id") != admin_id:
        raise ValueError("ToR needs the reserved admin NIC; add the admin network with MAC " + MAC + " to the owned stack manifest and reconcile the stack, allowing only the ToR restart")
    if machine.get("state") != "running":
        raise ValueError("modeled-DPF ToR is not running")


def validate_profiles(configmap):
    profiles = {}
    for value in configmap.get("data", {}).values():
        try:
            p = tomllib.loads(value).get("fnn", {}).get("routing_profiles")
        except tomllib.TOMLDecodeError:
            continue
        if p:
            # NICo exposes the same configuration under its current and legacy
            # filenames. Compare parsed routing data, not aliases or TOML text;
            # distinct profiles must still fail before any network mutation.
            profiles[json.dumps(p, sort_keys=True, separators=(",", ":"))] = p
    if len(profiles) != 1:
        raise ValueError("expected one live NICo FNN routing-profile configuration")
    selected = next(iter(profiles.values()))
    for name, export in (("INTERNAL", 50200), ("EXTERNAL", 50500)):
        profile = selected[name]
        imports = {(v["asn"], v["vni"]) for v in profile["route_target_imports"]}
        exports = {(v["asn"], v["vni"]) for v in profile["route_targets_on_exports"]}
        if (4266030000, 50100) not in imports or (4266030000, export) not in exports:
            raise ValueError("unsupported live NICo " + name + " route-target contract")


def validate_host_addresses(links, c):
    reserved = {c["controller_ip"], c["gateway_ip"]}
    for link in links:
        if reserved & {a.get("local") for a in link.get("addr_info", [])}:
            raise ValueError("reserved admin address is already assigned on the host")
    admin = [link for link in links if link["ifname"] == "nico-vm-admin"]
    if len(admin) != 1 or not any(a.get("local") == "192.168.49.250" and a.get("prefixlen") == 24 for a in admin[0].get("addr_info", [])):
        raise ValueError("owned admin bridge does not have the reference admin subnet")


def controller_deployment(deployments):
    matches = [d for d in deployments if "baremetal-instance-controller" in d["metadata"]["name"]]
    if len(matches) > 1:
        raise ValueError("ambiguous baremetal controller deployment")
    return matches[0] if matches else None


def occupancy(pods, services, deployment, controller_ip, gateway_ip):
    """Allow an existing controller only when it matches this Helm deployment."""
    allowed = {controller_ip: [], gateway_ip: [MAC]}
    labels = deployment["spec"]["selector"].get("matchLabels", {}) if deployment else {}
    for pod in pods:
        metadata = pod["metadata"]
        own = bool(labels) and metadata.get("namespace") == "launchlayer-dh" and all(metadata.get("labels", {}).get(k) == v for k, v in labels.items())
        networks = json.loads(metadata.get("annotations", {}).get("k8s.v1.cni.cncf.io/network-status", "[]"))
        requested = metadata.get("annotations", {}).get("k8s.v1.cni.cncf.io/networks", "[]")
        if requested.startswith("["):
            networks += json.loads(requested)
        for network in networks:
            for value in network.get("ips", []):
                address = value.split("/")[0]
                if address not in allowed:
                    continue
                if address != controller_ip or not own:
                    raise ValueError("reserved admin address is already assigned to pod " + metadata["name"])
                if network.get("mac"):
                    allowed[address].append(network["mac"].lower())
    for service in services:
        spec = service.get("spec", {})
        ips = spec.get("externalIPs", []) + [spec.get("loadBalancerIP", "")]
        ips += [x.get("ip", "") for x in service.get("status", {}).get("loadBalancer", {}).get("ingress", [])]
        if set(ips) & set(allowed):
            raise ValueError("reserved admin address is assigned to a Service")
    return allowed


# Raw ARP probes avoid requiring an extra host package. Only verified owned MACs
# may answer; probe both replies and concurrent requests, never trust a stale cache.
ARP_PROBE = r'''
import json, socket, struct, sys, time
from pathlib import Path
allowed=json.loads(sys.argv[1]); interface="nico-vm-admin"
mac=bytes.fromhex(Path("/sys/class/net/"+interface+"/address").read_text().strip().replace(":",""))
s=socket.socket(socket.AF_PACKET,socket.SOCK_RAW,socket.htons(0x0806)); s.bind((interface,0)); s.settimeout(.2)
for attempt in range(3):
 for ip in allowed:
  packet=b"\xff"*6+mac+struct.pack("!H",0x0806)+struct.pack("!HHBBH",1,0x0800,6,4,1)+mac+b"\x00"*4+b"\x00"*6+socket.inet_aton(ip)
  s.send(packet)
 deadline=time.monotonic()+1
 while time.monotonic()<deadline:
  try: p=s.recv(2048)
  except socket.timeout: continue
  if len(p)<42 or p[12:14]!=b"\x08\x06": continue
  sender=socket.inet_ntoa(p[28:32]); hw=p[22:28].hex(":")
  target=socket.inet_ntoa(p[38:42])
  if hw==mac.hex(":"): continue
  candidate=sender if sender in allowed else target if sender=="0.0.0.0" and target in allowed else None
  if candidate and hw not in allowed[candidate]: raise SystemExit("admin address occupied: "+candidate+" by "+hw)
'''


def route_without_server_defaults(container):
    result = copy.deepcopy(container)
    for key, default in (("resources", {}), ("terminationMessagePath", "/dev/termination-log"),
                         ("terminationMessagePolicy", "File")):
        if result.get(key) == default:
            result.pop(key)
    return result


def pxe_patch(current, c):
    template = current["spec"]["template"]
    networks = json.loads(template["metadata"]["annotations"]["k8s.v1.cni.cncf.io/networks"])
    admin = [n for n in networks if n.get("name") == "vm-admin" and n.get("interface") == "admin"]
    if len(admin) != 1 or "192.168.49.201/32" not in admin[0].get("ips", []):
        raise ValueError("PXE does not expose the expected DPF admin VIP/interface")
    inits = copy.deepcopy(template["spec"].get("initContainers", []))
    if not any(v["name"] == "nico-local-pxe-artifacts" for v in inits):
        raise ValueError("DPF PXE artifact init container is missing")
    route = {"name": INIT, "image": c["route_image"], "imagePullPolicy": "IfNotPresent",
             "command": ["sh", "-ec", f"ip route replace {site_prefix(c)} via {c['gateway_ip']} dev admin src 192.168.49.201 mtu 1450"],
             "securityContext": {"capabilities": {"add": ["NET_ADMIN"]}}}
    old = [v for v in inits if v["name"] == INIT]
    replace_old = False
    if old and [route_without_server_defaults(v) for v in old] != [route]:
        # Main sets this only from the matching owned state record, after the
        # exact live PXE snapshot check. No arbitrary route is adopted.
        previous = c.get("_previous_site_prefix")
        prior = copy.deepcopy(route)
        if previous:
            prior["command"][2] = prior["command"][2].replace(site_prefix(c), previous, 1)
        if not previous or [route_without_server_defaults(v) for v in old] != [prior]:
            raise ValueError("existing DPF tenant route differs; refusing to overwrite")
        replace_old = True
    updates = []
    if not old or replace_old:
        if replace_old:
            inits = [route if v.get("name") == INIT else v for v in inits]
        else:
            inits.append(route)
        updates.append({"op": "add", "path": "/spec/template/spec/initContainers", "value": inits})
    secret = c.get("route_pull_secret_name", "")
    pulls = copy.deepcopy(template["spec"].get("imagePullSecrets", []))
    if secret and not any(v.get("name") == secret for v in pulls):
        pulls.append({"name": secret})
        updates.append({"op": "add", "path": "/spec/template/spec/imagePullSecrets", "value": pulls})
    if not updates:
        return []
    return [{"op": "test", "path": "/metadata/resourceVersion", "value": current["metadata"]["resourceVersion"]}, *updates]


def validate_pull_secret(c):
    secret = c.get("route_pull_secret_name", "")
    if not secret:
        return
    for namespace in ("nico-system", "launchlayer-dh"):
        # Read only metadata and type. Credential data must never enter logs.
        kind = kube("-n", namespace, "get", "secret", secret, "-o", "jsonpath={.type}").strip()
        if kind != "kubernetes.io/dockerconfigjson":
            raise ValueError("route pull secret must be a dockerconfigjson Secret in " + namespace)


def projection(resource):
    result = {key: copy.deepcopy(resource[key]) for key in ("spec", "data", "type") if key in resource}
    # Kubernetes defaults the newly added init before returning the live
    # Deployment. Normalize only that owned container for comparisons; retain
    # exact original/returned snapshots for teardown and interrupted updates.
    inits = result.get("spec", {}).get("template", {}).get("spec", {}).get("initContainers", [])
    for index, container in enumerate(inits):
        if container.get("name") == INIT:
            inits[index] = route_without_server_defaults(container)
    annotations = resource.get("metadata", {}).get("annotations", {})
    result["metadata"] = {"annotations": {k: v for k, v in annotations.items() if k in ("k8s.v1.cni.cncf.io/networks", "metallb.universe.tf/loadBalancerIPs")}}
    return result


def validate_pxe_snapshot(current, recorded):
    if current["metadata"]["uid"] != recorded["metadata"]["uid"] or projection(current) != projection(recorded):
        raise ValueError("PXE changed outside the owned DPF attachment; refusing to extend its restore snapshot")


def recover_pxe_update(current, applied, pending):
    """Finish an interrupted owned patch without accepting an unrelated edit."""
    before, expected = pending["before"], pending["expected"]
    if current["metadata"]["uid"] != before["metadata"]["uid"]:
        raise ValueError("PXE was recreated during gateway update")
    if projection(applied[PXE_KEY]) not in (projection(before), projection(expected)):
        raise ValueError("DPF PXE snapshot changed during gateway update")
    if projection(current) == projection(before):
        return applied
    if projection(current) != projection(expected):
        raise ValueError("PXE changed outside the interrupted gateway update")
    result = copy.deepcopy(applied)
    result[PXE_KEY] = current
    return result


def frr_config(c):
    return f'''vrf dsx-services
 vni 50100
exit-vrf
router bgp 65000
 address-family ipv4 unicast
  network 10.120.0.1/32
 exit-address-family
 address-family l2vpn evpn
  advertise-all-vni
 exit-address-family
exit
router bgp 65000 vrf dsx-services
 bgp router-id 10.120.0.1
 address-family ipv4 unicast
  network 192.168.49.201/32
  network {c['controller_ip']}/32
  network 0.0.0.0/0
 exit-address-family
 address-family l2vpn evpn
  advertise ipv4 unicast
  route-target import 4266030000:50200
  route-target import 4266030000:50500
  route-target export 4266030000:50100
 exit-address-family
exit
'''


def values(c):
    return {"baremetalInstanceController": {
        "podAnnotations": {"k8s.v1.cni.cncf.io/networks": json.dumps([{"name": "vm-admin", "namespace": "nico-system", "interface": "admin", "ips": [c["controller_ip"] + "/24"]}])},
        "initContainers": [{"name": "tenant-route", "image": c["route_image"], "imagePullPolicy": "IfNotPresent",
                            "command": ["sh", "-ec", f"ip route replace {site_prefix(c)} via {c['gateway_ip']} dev admin src {c['controller_ip']} mtu 1450"],
                            "securityContext": {"capabilities": {"add": ["NET_ADMIN"]}}}]}}


INSTALL = r'''
import json, os, sys
from pathlib import Path
p=json.loads(sys.argv[1]); root=Path("/etc/dante-dpf-services"); marker=root/"owner"
if root.is_symlink() or (root.exists() and (not marker.is_file() or marker.read_text()!=p["owner"])):
 raise SystemExit("unowned ToR gateway configuration")
for path in p["files"]:
 dest=Path(path)
 if dest.is_symlink() or dest.parent.resolve() != dest.parent or (dest.exists() and not marker.exists()): raise SystemExit("unowned gateway file: "+path)
root.mkdir(mode=0o700,exist_ok=True); marker.write_text(p["owner"])
Path("/etc/systemd/system/frr.service.d").mkdir(mode=0o755,exist_ok=True)
for path, content in p["files"].items():
 dest=Path(path); temp=dest.with_name(dest.name+".dante-tmp")
 if temp.exists() or temp.is_symlink(): raise SystemExit("interrupted gateway write: "+str(temp))
 with temp.open("x") as f: f.write(content)
 # networkd runs as systemd-network and must read this non-secret link config.
 mode = 0o644 if dest.parent == Path("/etc/systemd/network") else 0o600
 temp.chmod(0o700 if path.endswith("setup.sh") else mode); temp.replace(dest)
'''


def install_gateway(vm, c, owner):
    script = c["gateway_script"].replace("__CONTROLLER__", c["controller_ip"]).replace("__GATEWAY__", c["gateway_ip"]).replace("__OWNER__", shlex.quote(owner)).replace("__SITE_PREFIX__", shlex.quote(site_prefix(c))).replace("__PREVIOUS_PREFIX__", shlex.quote(c.get("_previous_site_prefix", site_prefix(c))))
    files = {"/etc/dante-dpf-services/setup.sh": script,
             "/etc/systemd/system/frr.service.d/90-dante-dpf-services.conf": "[Service]\nExecStartPost=/bin/systemctl --no-block restart dante-dpf-services.service\n",
             "/etc/dante-dpf-services/frr.conf": frr_config(c),
             "/etc/systemd/network/04-dante-dpf-services.network": "[Match]\nMACAddress=" + MAC + "\n[Network]\nDHCP=no\nLinkLocalAddressing=no\nIPv6AcceptRA=no\n[RoutingPolicyRule]\nTo=" + site_prefix(c) + "\nTable=10050100\nPriority=900\n",
             "/etc/systemd/system/dante-dpf-services.service": "[Unit]\nDescription=DANTE modeled-DPF services gateway\nAfter=nico-local-fabric.service frr.service\nRequires=frr.service nico-local-fabric.service\n[Service]\nType=oneshot\nRemainAfterExit=yes\nExecStart=/etc/dante-dpf-services/setup.sh\n[Install]\nWantedBy=multi-user.target\n"}
    run(*vm, "shell", TOR, "--", "sudo", "-n", "python3", "-c", INSTALL, json.dumps({"owner": owner, "files": files}))
    run(*vm, "shell", TOR, "--", "sudo", "-n", "systemctl", "daemon-reload")
    run(*vm, "shell", TOR, "--", "sudo", "-n", "systemctl", "enable", "dante-dpf-services.service")
    run(*vm, "shell", TOR, "--", "sudo", "-n", "systemctl", "restart", "dante-dpf-services.service")


def verify(vm, c):
    bgp = run(*vm, "shell", TOR, "--", "sudo", "-n", "vtysh", "-c", "show bgp vrf dsx-services ipv4 unicast json")
    routes = json.loads(bgp).get("routes", {})
    for prefix in (c["controller_ip"] + "/32", "192.168.49.201/32", "0.0.0.0/0"):
        if not routes.get(prefix):
            raise ValueError("services gateway does not advertise " + prefix)
    summary = json.loads(run(*vm, "shell", TOR, "--", "sudo", "-n", "vtysh", "-c", "show bgp l2vpn evpn summary json"))
    peers = summary.get("peers", {})
    if not peers:
        peers = summary.get("l2VpnEvpn", {}).get("peers", {})
    if len([p for p in peers.values() if p.get("state") == "Established"]) < 6:
        raise ValueError("services gateway requires all six native EVPN peers established")
    kube("-n", "nico-system", "rollout", "status", "deployment/nico-pxe", "--timeout=180s")
    route = kube("-n", "nico-system", "exec", "deployment/nico-pxe", "--", "ip", "route", "show", site_prefix(c))
    if not route.split() or route.split()[0] != site_prefix(c) or f"via {c['gateway_ip']} dev admin" not in route:
        raise ValueError("PXE return route is absent on admin")
    deployment = controller_deployment(obj("-n", "launchlayer-dh", "get", "deployments")["items"])
    if not deployment:
        raise ValueError("baremetal controller deployment is absent")
    expected_route = values(c)["baremetalInstanceController"]["initContainers"][0]
    actual_routes = [v for v in deployment["spec"]["template"]["spec"].get("initContainers", []) if v.get("name") == "tenant-route"]
    if len(actual_routes) != 1 or actual_routes[0].get("command") != expected_route["command"]:
        raise ValueError("controller return-route prefix differs from selected site")
    name = "deployment/" + deployment["metadata"]["name"]
    kube("-n", "launchlayer-dh", "rollout", "status", name, "--timeout=180s")
    # Distroless controllers need not contain ip; verify the applied Multus
    # status and successful init container instead of weakening readiness.
    labels = deployment["spec"]["selector"]["matchLabels"]
    pods = obj("-n", "launchlayer-dh", "get", "pods", "-l", ",".join(k + "=" + v for k, v in labels.items()))["items"]
    for pod in pods:
        networks = json.loads(pod["metadata"].get("annotations", {}).get("k8s.v1.cni.cncf.io/network-status", "[]"))
        route_init = [i for i in pod.get("status", {}).get("initContainerStatuses", []) if i["name"] == "tenant-route" and i.get("state", {}).get("terminated", {}).get("exitCode") == 0]
        if route_init and any(n.get("interface") == "admin" and c["controller_ip"] in n.get("ips", []) for n in networks):
            print("modeled-DPF services gateway verified: six EVPN peers, controller admin attachment, PXE return route")
            return
    raise ValueError("controller admin attachment/return-route init is not ready")


def main(c):
    c["site_prefix"] = site_prefix(c)
    c.pop("_previous_site_prefix", None)
    for key in ("controller_ip", "gateway_ip"):
        ip = ipaddress.IPv4Address(c[key])
        if ip not in ipaddress.IPv4Network("192.168.49.0/24") or not 233 <= int(str(ip).split(".")[-1]) <= 254 or str(ip) == "192.168.49.250":
            raise ValueError("address is outside the reserved admin range")
    if c["controller_ip"] == c["gateway_ip"]:
        raise ValueError("controller and gateway addresses must differ")
    if c["mode"] not in ("prepare", "verify"):
        raise ValueError("unknown tenant network operation")
    validate_pull_secret(c)
    working = Path(c["working_directory"])
    runtime = working / "dpf/runtime"
    if working.resolve() != working or runtime.resolve() != runtime:
        raise ValueError("DPF runtime must not traverse symlinks")
    if (runtime / ".dante-owned").read_text().strip() != str(runtime) or (runtime / "destroyed").exists():
        raise ValueError("DPF runtime is not active and owned")
    lock_fd = os.open(working / "dpf/lifecycle.lock", os.O_WRONLY | os.O_CREAT | os.O_NOFOLLOW, 0o600)
    # Retain the lock until process exit, sharing the adapter lifecycle lock.
    fcntl.flock(lock_fd, fcntl.LOCK_EX | fcntl.LOCK_NB)
    config = json.loads((runtime / "config.json").read_text())
    if config["working_directory"] != str(working):
        raise ValueError("DPF runtime ownership/configuration mismatch")
    vm = [str(working / "bin/vm"), "--state-dir", str(working / "state")]
    recorded = json.loads((runtime / "networks" / (ADMIN + ".json")).read_text())
    current = json.loads(run(*vm, "network", "inspect", "--format", "json", ADMIN))
    admin_id = network_id(recorded)
    if not admin_id or admin_id != network_id(current):
        raise ValueError("DPF admin network identity changed")
    bridge = json.loads(run("ip", "-j", "link", "show", "nico-vm-admin"))[0]
    if bridge.get("ifalias") != "dante-nico-dpf:" + str(runtime):
        raise ValueError("DPF admin bridge ownership changed")
    validate_host_addresses(json.loads(run("ip", "-j", "-4", "address", "show")), c)
    machine = json.loads(run(*vm, "inspect", TOR))
    validate_machine(machine, admin_id)
    validate_profiles(obj("-n", "nico-system", "get", "configmap", "nico-api-site-config-files"))
    if c["mode"] == "verify":
        verify(vm, c)
        return
    state_dir = runtime / "services-gateway"
    if state_dir.is_symlink():
        raise ValueError("gateway state directory is a symlink")
    state_dir.mkdir(mode=0o700, exist_ok=True)
    owner = "dante-dpf-services:" + machine["id"]
    identity = {k: c[k] for k in ("working_directory", "controller_ip", "gateway_ip", "route_image", "site_prefix")}
    identity.update(tor_id=machine["id"], network_id=admin_id)
    marker = state_dir / "state.json"
    if marker.is_symlink():
        raise ValueError("gateway identity marker is a symlink")
    c["_previous_site_prefix"] = previous_prefix(json.loads(marker.read_text()) if marker.exists() else None, identity)
    namespace = kube("get", "namespace", "launchlayer-dh", "--ignore-not-found", "-o", "name").strip()
    deployment = controller_deployment(obj("-n", "launchlayer-dh", "get", "deployments")["items"]) if namespace else None
    allowed = occupancy(obj("get", "pods", "-A")["items"], obj("get", "services", "-A")["items"], deployment, c["controller_ip"], c["gateway_ip"])
    run("sudo", "-n", "python3", "-c", ARP_PROBE, json.dumps(allowed))
    applied_path = runtime / "backups/kubernetes-after.json"
    applied = json.loads(applied_path.read_text())
    pxe = obj("-n", "nico-system", "get", "deployment", "nico-pxe")
    pending_path = state_dir / "pxe-pending.json"
    if pending_path.exists():
        applied = recover_pxe_update(pxe, applied, json.loads(pending_path.read_text()))
        atomic(applied_path, json.dumps(applied))
        pending_path.unlink()
    validate_pxe_snapshot(pxe, applied[PXE_KEY])
    patch = pxe_patch(pxe, c)
    # Retain the old identity until both gateway and PXE have switched. A
    # retry can then finish either side of an interrupted owned migration.
    if not marker.exists():
        atomic(marker, json.dumps(identity, sort_keys=True))
    install_gateway(vm, c, owner)
    if patch:
        expected = copy.deepcopy(pxe)
        for update in patch[1:]:
            expected["spec"]["template"]["spec"][update["path"].rsplit("/", 1)[1]] = update["value"]
        atomic(pending_path, json.dumps({"before": pxe, "expected": expected}))
        changed = json.loads(kube("-n", "nico-system", "patch", "deployment", "nico-pxe", "--type=json", "-p", json.dumps(patch), "-o", "json"))
        # Extend only this owned object's after-image; original before-image is
        # untouched, so DPF teardown still restores the exact pre-attachment PXE.
        if json.loads(applied_path.read_text()) != applied:
            raise ValueError("DPF restore snapshot changed concurrently")
        applied[PXE_KEY] = changed
        atomic(applied_path, json.dumps(applied))
        pending_path.unlink()
    atomic(state_dir / "values.json", json.dumps(values(c), indent=2))
    atomic(marker, json.dumps(identity, sort_keys=True))
    kube("-n", "nico-system", "rollout", "status", "deployment/nico-pxe", "--timeout=180s")
    print("modeled-DPF services gateway prepared on the owned ToR")


if __name__ == "__main__":
    main(json.loads(os.environ["DANTE_DPF_TENANT_NETWORK"]))
