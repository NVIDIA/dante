#!/usr/bin/python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Attach a kubelet-allocated software SF to the requested DPF bridge and pod."""
import fcntl
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
import sys

VENDOR = "/opt/cni/bin/ovs"
DRIVER = "/opt/cni/bin/host-device"
STATE = Path("/run/dsx-guestless-sf")
SF = re.compile(r"dsxsf(?:[0-2][0-9]|3[0-2])")
REP_MTU = 9216  # BF3 workshop fabric. HBN raises its pod-side uplink MTU after ADD.


def run(*args, **kwargs):
    return subprocess.check_output(args, **kwargs)


def links():
    # Ubuntu's iproute2 can print a non-JSON fan-map token for Flannel VXLAN.
    # Keep all names for collision checks and request details only for veths.
    result = {i["ifname"]: i for i in json.loads(run("ip", "-j", "link", "show"))}
    for link in json.loads(run("ip", "-j", "-d", "link", "show", "type", "veth")):
        result[link["ifname"]] = link
    return result


def reconcile():
    found = links()
    for index in range(33):
        port = f"dsxrep{index:02}"
        device = f"dsxsf{index:02}"
        owner = "dsx-guestless/" + device
        if port not in found:
            if device in found:
                raise ValueError(f"orphan or foreign interface {device}")
            run("ip", "link", "add", "name", port, "type", "veth", "peer", "name", device)
            run("ip", "link", "set", port, "alias", owner)
        elif found[port].get("ifalias") != owner or found[port].get("linkinfo", {}).get("info_kind") != "veth":
            raise ValueError(f"foreign interface {port}")
        if "UP" not in found.get(port, {}).get("flags", []):
            run("ip", "link", "set", port, "up")


def delegate(binary, config, command):
    return run(binary, input=json.dumps(config).encode(), env=dict(os.environ, CNI_COMMAND=command))


def ovs(*args):
    return run("ovs-vsctl", "--timeout=5", *args)


def host_ports():
    yield "pf0hpf", "c1pf0", "phost", "br-vpc"
    for index in range(14):
        yield f"pf0vf{index}", f"c1pf0vf{index}", f"pvf{index}", f"br-vf{index}"


def prepare_host_ports():
    # Each host bridge reaches the service-chain switch through its own veth.
    # Publish the two switchdev attributes consumed by the stock node controller.
    devices = links()
    switch_id = hashlib.sha256(os.uname().nodename.encode()).hexdigest()[:16]
    for name, physical_name, peer, bridge in host_ports():
        alias = "dsx-guestless/" + name
        if name not in devices and peer not in devices:
            run("ip", "link", "add", name, "type", "veth", "peer", "name", peer)
            run("ip", "link", "set", name, "alias", alias)
            devices = links()
        left, right = devices.get(name, {}), devices.get(peer, {})
        if (left.get("ifalias") != alias or left.get("linkinfo", {}).get("info_kind") != "veth"
                or left.get("link") != peer or right.get("link") != name):
            raise ValueError("foreign or incomplete host representor " + name)
        for end in (name, peer):
            run("ip", "link", "set", end, "mtu", str(REP_MTU), "up")
            run("ethtool", "-K", end, "tx", "off")
        ovs("--may-exist", "add-port", bridge, peer)
        directory = Path("/var/lib/dsx/guestless-host-ports", name)
        directory.mkdir(parents=True, exist_ok=True)
        for attr, value in [("phys_port_name", physical_name), ("phys_switch_id", switch_id)]:
            (directory / attr).write_text(value + "\n")


def restore_host_port_types():
    # Convert only SFC-created DPDK rows for our kernel-backed representors.
    dpdk = set(ovs("--bare", "--columns=name", "find", "Interface", "type=dpdk").decode().splitlines())
    for name, _, _, _ in host_ports():
        if (name in dpdk and Path("/sys/class/net", name, "ifalias").read_text().strip() == "dsx-guestless/"+name
                and ovs("port-to-br", name).strip() == b"br-sfc"):
            ovs("--if-exists", "set", "Interface", name, "type=system")


def restore_uplinks():
    for port in ("p0", "p1"):
        binding = Path("/var/lib/dsx/guestless-uplinks", port)
        address = Path("/sys/class/net", port, "address")
        if not binding.exists() or not address.exists():
            continue
        if binding.read_bytes().strip() != address.read_bytes().strip():
            continue
        # The Port and Interface may disappear during stock SFC reconciliation.
        # Find the physical row and qualify its bridge before changing its type.
        row = ovs("--bare", "--columns=_uuid", "find", "Interface", "name="+port, "type=dpdk").decode().strip()
        if not row:
            continue
        if not ovs("--bare", "--columns=_uuid", "find", "Port", "name="+port,
                   "interfaces="+row, "external_ids:dpf-type=physical").strip():
            continue
        if ovs("port-to-br", port).strip() == b"br-sfc":
            ovs("--if-exists", "set", "Interface", row, "type=system")


def patch_ports(port, iface):
    hbn, sfc = "p"+port+"brhbn", "p"+port+"brsfc"
    ovs("--may-exist", "add-port", "br-hbn", hbn, "--", "set", "Interface", hbn, "type=patch",
        "options:peer="+sfc, "external_ids:hbn_rep_ofport="+port, "external_ids:hbn_netdev="+iface,
        "--", "--may-exist", "add-port", "br-sfc", sfc, "--", "set", "Interface", sfc, "type=patch",
        "options:peer="+hbn, "external_ids:iface-id="+port, "external_ids:dpf-id="+iface,
        "--", "set", "Port", sfc, "external_ids:owner=ovs-cni.network.kubevirt.io")
    # nl2docad requests br-hbn port 1 for vxlan0 and uses that number in
    # its tunnel actions. Multus can attach the first veth before HBN starts.
    # Preserve other assignments, including port 1 on the separate SFC bridge.
    reserve = []
    for name in (port, hbn, sfc):
        number = int(ovs("get", "Interface", name, "ofport"))
        if not 0 < number < 0xff00:
            raise ValueError(f"unusable OpenFlow port on {name}")
        if name != sfc and number == 1:
            number = free_hbn_ofport()
        if reserve:
            reserve.append("--")
        reserve.extend(["set", "Interface", name, f"ofport_request={number}"])
    ovs(*reserve)


def free_hbn_ofport():
    names = set(ovs("list-ifaces", "br-hbn").decode().splitlines())
    rows = json.loads(ovs("--format=json", "--columns=name,ofport,ofport_request",
                          "list", "Interface"))["data"]
    used = {value for name, actual, requested in rows if name in names
            for value in (actual, requested) if isinstance(value, int)}
    for number in range(64, 0xff00):
        if number not in used:
            return number
    raise ValueError("no free OpenFlow port on br-hbn")


def restore_patch_ports():
    # A new sandbox can receive different SFs from its predecessor. Clear all
    # expired bindings before publishing the device pool to kubelet, otherwise
    # HBN can discover two hardware port mappings for the same pod interface.
    owned = ovs("--bare", "--columns=name", "find", "Port",
                "external_ids:owner=ovs-cni.network.kubevirt.io").decode().splitlines()
    for port in owned:
        if re.fullmatch(r"dsxrep(?:[0-2][0-9]|3[0-2])", port):
            reclaim_expired_port("dsxsf" + port[-2:], port)
    # Adopt existing allocations on worker upgrade. The SFC controller uses
    # the Port's CNI owner to distinguish these pairs from obsolete CR ports.
    for record in STATE.glob("*.json"):
        saved = json.loads(record.read_bytes())
        if not saved.get("result"):
            continue
        endpoint, = saved["result"]["interfaces"]
        if attached(saved["netns"], endpoint["name"], saved["device"]):
            port = "dsxrep"+saved["device"][-2:]
            ovs("set", "Interface", port, f"mtu_request={REP_MTU}")
            run("nsenter", "--net="+saved["netns"], "ethtool", "-K", endpoint["name"], "tx", "off")
            if saved["bridge"] == "br-hbn":
                patch_ports(port, endpoint["name"])


def detach(bridge, port):
    args = ["--if-exists", "del-port", bridge, port]
    if bridge == "br-hbn":
        for name in ("br-hbn", "br-sfc"):
            args += ["--", "--if-exists", "del-port", name, "p"+port+name.replace("-", "")]
    ovs(*args)


def reclaim_expired_port(device, port):
    # OVSDB survives a worker restart. Its CNI journal and network namespaces do not.
    if not Path("/sys/class/net", device).exists():
        return
    rep = Path("/sys/class/net", port, "ifalias")
    if not rep.exists() or rep.read_text().strip() != "dsx-guestless/" + device:
        return
    previous = ovs("--bare", "--columns=name", "find", "Port", "name=" + port,
                   "external_ids:owner=ovs-cni.network.kubevirt.io").strip()
    if not previous:
        return
    saved = ovs("--if-exists", "get", "Port", port, "external_ids:contNetns").strip()
    if not saved or saved == b"[]":
        return
    netns = Path(json.loads(saved))
    if netns.parent not in (Path("/var/run/netns"), Path("/run/netns")) or netns.exists():
        return
    bridge = ovs("port-to-br", port).decode().strip()
    if bridge in ("br-sfc", "br-hbn"):
        detach(bridge, port)


def write_record(path, value):
    tmp = path.with_suffix(".tmp")
    tmp.write_text(json.dumps(value))
    tmp.replace(path)


def attached(netns, iface, device):
    if not netns or not Path(netns).exists():
        return False
    reply = subprocess.run(["nsenter", "--net="+netns, "ip", "-j", "link", "show", "dev", iface],
                           capture_output=True, check=False)
    if reply.returncode:
        return False
    endpoint, = json.loads(reply.stdout)
    # HBN can clear the host-device alias. Verify both ends of the owned
    # veth pair before restoring that alias for the stock driver's DEL.
    port = "dsxrep" + device[-2:]
    peer, = json.loads(run("ip", "-j", "-d", "link", "show", port))
    if (peer.get("ifalias") != "dsx-guestless/"+device or
            endpoint.get("link_index") != peer["ifindex"] or peer.get("link_index") != endpoint["ifindex"]):
        return False
    if endpoint.get("ifalias") != device:
        run("nsenter", "--net="+netns, "ip", "link", "set", "dev", iface, "alias", device)
    return True


def process(config):
    cmd = os.environ["CNI_COMMAND"]
    cid = os.environ.get("CNI_CONTAINERID", "")
    iface = os.environ.get("CNI_IFNAME", "")
    netns = os.environ.get("CNI_NETNS", "")
    key = hashlib.sha256(json.dumps([cid, iface, config.get("name")]).encode()).hexdigest()
    record = STATE / (key + ".json")
    device = config.get("deviceID") or config.get("runtimeConfig", {}).get("deviceID", "")
    if record.exists():
        saved = json.loads(record.read_bytes())
        if device and device != saved["device"]:
            raise ValueError("SF allocation changed for an existing pod attachment")
        device = saved["device"]
    if not SF.fullmatch(device):
        return delegate(VENDOR, config, cmd)
    bridge = config["bridge"]
    if bridge not in {"br-sfc", "br-hbn"} or config.get("ipam"):
        raise ValueError("unsupported guestless SF network")
    port = "dsxrep" + device[-2:]
    spec = {k: config[k] for k in ("cniVersion", "name")}
    spec.update(type="host-device", device=device)
    if cmd == "ADD":
        reclaim_expired_port(device, port)
    if cmd != "DEL":
        for other in STATE.glob("*.json"):
            if other == record:
                continue
            prior = json.loads(other.read_bytes())
            if prior["device"] != device:
                continue
            if prior.get("netns") and not Path(prior["netns"]).exists() and device in links():
                detach(prior["bridge"], port)
                other.unlink()
                continue
            raise ValueError("SF already assigned to a different attachment")
    if cmd == "DEL":
        if not record.exists():
            return b""
        if attached(netns, iface, device):
            delegate(DRIVER, spec, cmd)
        detach(bridge, port)
        record.unlink()
        return b""
    if cmd == "CHECK":
        if not record.exists() or ovs("port-to-br", port).decode().strip() != bridge:
            raise ValueError("SF port is missing")
        if not attached(netns, iface, device):
            raise ValueError("allocated endpoint is missing from the pod")
        return b""
    if cmd != "ADD":
        raise ValueError("unsupported CNI command " + cmd)
    args = dict(field.split("=", 1) for field in os.environ["CNI_ARGS"].split(";") if "=" in field)
    dpf = "/".join([args["K8S_POD_NAMESPACE"], args["K8S_POD_NAME"], iface])
    mtu = int(config.get("args", {}).get("cni", {}).get("mtu", config.get("mtu", 1500)))
    if not 528 < mtu <= REP_MTU:
        raise ValueError("invalid SF MTU")
    reconcile()
    if record.exists() and attached(netns, iface, device):
        if saved.get("result") and ovs("port-to-br", port).decode().strip() == bridge:
            return json.dumps(saved["result"]).encode()
        delegate(DRIVER, spec, "DEL")
    binding = {"device": device, "netns": netns, "bridge": bridge}
    write_record(record, binding)
    try:
        run("ip", "link", "set", device, "mtu", str(mtu))
        # Software OVS reads AF_PACKET frames before a NIC would complete
        # TX checksums. Complete them at the sending end of the veth pair.
        run("ethtool", "-K", device, "tx", "off")
        run("ip", "link", "set", port, "mtu", str(REP_MTU))
        result = json.loads(delegate(DRIVER, spec, cmd))
        mac = result["interfaces"][0]["mac"]
        ovs("--may-exist", "add-port", bridge, port, "--", "set", "Interface", port,
            f"mtu_request={REP_MTU}",
            "external_ids:dpf-id=" + dpf, "external_ids:iface-mac=" + mac,
            "--", "set", "Port", port, "external_ids:owner=ovs-cni.network.kubevirt.io",
            "external_ids:contPodUid=" + args.get("K8S_POD_UID", ""),
            "external_ids:contIface=" + iface, "external_ids:contNetns=" + netns)
        if bridge == "br-hbn":
            patch_ports(port, iface)
        write_record(record, dict(binding, result=result))
        return json.dumps(result).encode()
    except Exception:
        if attached(netns, iface, device):
            delegate(DRIVER, spec, "DEL")
        detach(bridge, port)
        record.unlink(missing_ok=True)
        raise


if __name__ == "__main__":
    try:
        STATE.mkdir(mode=0o700, exist_ok=True)
        with (STATE / "pool.lock").open("a") as lock:
            fcntl.flock(lock, fcntl.LOCK_EX)
            if sys.argv[1:] == ["prepare"]:
                reconcile()
                restore_uplinks()
                restore_host_port_types()
            elif sys.argv[1:] == ["host-ports"]:
                prepare_host_ports()
            elif sys.argv[1:] == ["restore-patches"]:
                restore_patch_ports()
            else:
                sys.stdout.buffer.write(process(json.load(sys.stdin)))
    except Exception as err:
        print(json.dumps({"cniVersion": "0.4.0", "code": 100, "msg": str(err)}))
        sys.exit(1)
