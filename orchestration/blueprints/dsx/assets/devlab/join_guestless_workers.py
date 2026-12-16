#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Bootstrap fleet-owned Incus kubelets into the DPF tenant cluster."""
import argparse
import base64
from concurrent.futures import ThreadPoolExecutor
from contextlib import ExitStack, nullcontext
from threading import BoundedSemaphore, Lock
from datetime import datetime, timedelta, timezone
import io
import ipaddress
import json
import os
from pathlib import Path
from hashlib import sha256
import re
import secrets
import shlex
import subprocess
import tarfile
import tempfile
import time

import yaml

from prepare_simulated_nodes import OWNER, SERIAL, call, ensure, get, tenant_access


def archive(files):
    buf = io.BytesIO()
    with tarfile.open(fileobj=buf, mode="w") as tar:
        for path, data in files.items():
            data = data if isinstance(data, bytes) else data.encode()
            header = tarfile.TarInfo(path)
            header.mode = 0o600
            header.size = len(data)
            tar.addfile(header, io.BytesIO(data))
    return buf.getvalue()


def kubeconfig(cluster, token):
    return json.dumps({"apiVersion": "v1", "kind": "Config", "current-context": "tenant",
                       "clusters": [{"name": "tenant", "cluster": cluster}],
                       "contexts": [{"name": "tenant", "context": {"cluster": "tenant", "user": "bootstrap"}}],
                       "users": [{"name": "bootstrap", "user": {"token": token}}]})


def verify_stock_init(pods, node, expected, inside):
    """Resolve the scheduled stock init through the worker CRI even before pod CNI works."""
    if not re.fullmatch(r"[\w.:/-]+@sha256:[0-9a-f]{64}", expected):
        raise ValueError("an immutable stock agent repository digest is required")
    agents = [p for p in pods if p["spec"].get("nodeName") == node
              and not p["metadata"].get("deletionTimestamp")
              and p["metadata"].get("labels", {}).get("svc.dpu.nvidia.com/dpudeployment-service") == "carbide-dpu-agent"]
    if len(agents) != 1:
        raise ValueError(f"{node}: expected one scheduled stock DPU agent, found {len(agents)}")
    pod = agents[0]
    if not any(r.get("controller") and r["kind"] == "DaemonSet" for r in pod["metadata"].get("ownerReferences", [])):
        raise ValueError(f"{node}: stock DPU agent has no controlling DaemonSet")
    inits = [c for c in pod["spec"].get("initContainers", []) if c["name"] == "nico-dpu-agent-init"]
    if len(inits) != 1:
        raise ValueError(f"{node}: expected one stock hardware init container")
    init = inits[0]
    declared = init["image"]
    repository, _, pinned = declared.partition("@")
    if ":" in repository.rsplit("/", 1)[-1]:
        repository = repository.rsplit(":", 1)[0]
    if repository != expected.split("@")[0] or (pinned and pinned != expected.split("@")[1]):
        raise ValueError(f"{node}: stock init image specification differs from the supplied digest")
    observed = next((c.get("imageID", "") for c in pod.get("status", {}).get("initContainerStatuses", [])
                     if c["name"] == init["name"]), "")
    if observed:
        if observed.split("://")[-1] != expected:
            raise ValueError(f"{node}: running stock init differs from the supplied digest")
        return
    # Pull the workload's actual reference. Pulling the supplied digest alone
    # would not detect a tag that now points to different bytes.
    inside("timeout", "120", "crictl", "pull", declared)
    status = json.loads(inside("crictl", "inspecti", declared))["status"]
    if expected not in status.get("repoDigests", []):
        raise ValueError(f"{node}: resolved stock init differs from the supplied digest")


_conntrack_lock = Lock()


def configure_conntrack(tenant, inside):
    system = [*tenant, "-n", "kube-system"]
    cm = get(system, "cm", "kube-proxy")
    proxy = yaml.safe_load(cm["data"]["config.conf"])
    ct = proxy.setdefault("conntrack", {})
    if ct.get("maxPerCore") not in (None, 0):
        raise ValueError("tenant kube-proxy has an explicit conntrack sizing policy")
    inside("sh", "-ec", "install -d -m 0700 /var/lib/dsx; touch /var/lib/dsx/preserve-conntrack-size")
    startup_plugin = inside("sh", "-ec", "if test -x /opt/nri/plugins/71-dsx-kube-proxy; then echo yes; fi")
    if not startup_plugin.strip() and ct.get("maxPerCore") is None:
        # Older worker images use the shared bootstrap setting until the
        # qualified hardware adapter can supply worker-local configuration.
        with _conntrack_lock:
            cm = get(system, "cm", "kube-proxy")
            proxy = yaml.safe_load(cm["data"]["config.conf"])
            ct = proxy.setdefault("conntrack", {})
            if ct.get("maxPerCore") not in (None, 0):
                raise ValueError("tenant kube-proxy has an explicit conntrack sizing policy")
            if ct.get("maxPerCore") == 0:
                return
            ct["maxPerCore"] = 0
            patch = {"metadata": {"resourceVersion": cm["metadata"]["resourceVersion"]},
                     "data": {"config.conf": yaml.safe_dump(proxy)}}
            call(system, "patch", "cm", "kube-proxy", "--type=merge", "-p", json.dumps(patch))


def bound_dpu_identity(record, parent, chassis, serial):
    device = record["device"]
    host = parent["device"]
    if (record["role"] != "dpu-os" or parent["role"] != "host-os" or host["label"] != chassis
            or device["type"] != "bluefield-dpu" or host["container"] != device["container"]
            or not any(a["kind"] == "pcie_card" and a["equipment"] == device["label"] for a in host["attachments"])):
        raise ValueError("DPU hardware record differs from its host attachment")
    system, = [i["serial_number"] for i in device["hardware_identity"] if i["kind"] == "system"]
    if system != serial:
        raise ValueError("bound DPU serial differs from its DPF device")
    interfaces = device["management_interfaces"]
    if len(host["attachments"]) > 1:
        boot, = host["boot_options"]
        if boot["interface"]["equipment"] != device["label"]:
            pf, = [i for i in interfaces if i["id"] == "host-pf"]
        else:
            pf, = [i for i in interfaces if i == parent["boot_interface"]]
    else:
        pf, = [i for i in interfaces if i == parent["boot_interface"]]
    oob, = [i for i in interfaces if i["id"] == "host"]
    bmc, = [i for i in interfaces if i["kind"] == "bmc"]
    return {"kind": device["type"], "serial": serial, "mac": bmc["mac"], "oob_mac": oob["mac"],
            "host_pf_mac": pf["mac"], "product_name": device["dmi"]["product_name"]}


def worker(args, tenant, cluster, name, serial, kubelet, flannel, *, preparation=None, begin_enrollment=None):
    if not re.fullmatch(r"node-(?:[0-9a-f]{2}-){5}[0-9a-f]{2}-device-(?:[0-9a-f]{2}-){5}[0-9a-f]{2}", name):
        raise ValueError("invalid DPF worker identity")
    def host(*cmd, data=None):
        if getattr(args, "local_incus", False):
            return subprocess.check_output(cmd, input=data, env={**os.environ, "INCUS_PROJECT": args.incus_project})
        return subprocess.check_output(["ssh", "-o", "BatchMode=yes", "-o", "StrictHostKeyChecking=yes",
                                        "-o", "UserKnownHostsFile="+args.known_hosts, "-i", args.key,
                                        "--", args.host, shlex.join(["sudo", "-n", "env", "INCUS_PROJECT="+args.incus_project, *cmd])], input=data)

    def bound_node():
        node = get(tenant, "node", name)
        if node is not None and (node["metadata"].get("labels", {}).get(OWNER) != args.fleet or
                                 node["metadata"].get("annotations", {}).get(SERIAL) != serial):
            raise ValueError("tenant Node identity changed")
        return node

    node = bound_node()
    def provision_worker():
        cmd = ["python3", "-", "--fleet", args.fleet, "--node", name, "--image", args.worker_image]
        for flag, value in (("--cni-plugins", args.cni_plugins), ("--http-registry", args.http_registry),
                            ("--http-registry-endpoint", args.http_registry_endpoint)):
            if value:
                cmd += [flag, value]
        host(*cmd, data=Path(__file__).with_name("guestless_worker_host.py").read_bytes())

    pinned_native_image = args.worker_image and re.fullmatch(r"[0-9a-f]{64}", args.worker_image)
    if args.worker_image and node is not None and not pinned_native_image:
        with preparation or nullcontext():
            provision_worker()

    def remote(*cmd, data=None):
        return host("incus", *cmd, data=data)

    def inside(*cmd, data=None):
        return remote("exec", name, "--", *cmd, data=data)

    def reserve_node(device):
        cluster_ref = device["spec"]["cluster"]
        if cluster_ref["name"] != args.cluster or cluster_ref["namespace"] != args.dpf_namespace:
            raise ValueError("DPU cluster differs from the fleet binding")
        ensure(tenant, "Node", name, args.fleet, kubelet_managed=True,
               metadata={"annotations": {SERIAL: serial}}, spec={"unschedulable": False,
               "taints": [{"key": OWNER, "value": args.fleet, "effect": "NoSchedule"}]})

    if remote("config", "get", name, "user.dsx.fleet").decode().strip() != args.fleet:
        raise ValueError("worker container is owned by another fleet")
    native = remote("config", "get", name, "user.dsx.role").strip() == b"dpu-os" and inside(
            "sh", "-c", "test ! -f /etc/devlab/hardware.json || echo native").strip()
    stock_join = native and inside("sh", "-c", "if test -f /usr/share/devlab/stock-kubeadm; then echo stock; fi").strip()
    if native:
        from native_dpu_bootstrap import start
        if inside("cat", "/etc/devlab/system-serial").decode().strip() != serial:
            raise ValueError("DPU OS hardware serial differs from its DPF binding")
        if stock_join and pinned_native_image:
            # kubeadm reads the hostname and machine ID on its first boot.
            with preparation or nullcontext():
                provision_worker()
        uid = start(["kubectl", "--kubeconfig", args.kubeconfig, "-n", args.dpf_namespace],
                    args.dpf_namespace, name, serial, inside, archive, preparation=preparation,
                    reserve_node=reserve_node if stock_join else None)
        node = bound_node()
    if begin_enrollment is not None:
        begin_enrollment()
    if node is not None and pinned_native_image and not stock_join:
        provision_worker()
    if node is None:
        # Stock DPF deletes the tenant Node on reprovision. Recreate its
        # ownership and scheduling boundary after this DPU's new boot receipt.
        dpf = ["kubectl", "--kubeconfig", args.kubeconfig, "-n", args.dpf_namespace]
        dpu = get(dpf, "dpu", name)
        if (not dpu or dpu["metadata"].get("deletionTimestamp")
                or dpu["spec"]["serialNumber"] != serial
                or not dpu.get("status", {}).get("agentStatus", {}).get("lastStartupTime")):
            raise ValueError("await the bound DPU's boot before rejoining its worker")
        if pinned_native_image and not stock_join:
            provision_worker()
        reserve_node(dpu)
    if args.project_hardware:
        verify_stock_init(get([*tenant, "-n", args.dpf_namespace], "pod"), name, args.hardware_probe_image, inside)
    if args.mft_package:
        if not args.mft_sha256 or not re.fullmatch("[a-f0-9]{64}", args.mft_sha256):
            raise ValueError("provide the selected MFT package digest")
        if host("sha256sum", "--", args.mft_package).split()[0].decode() != args.mft_sha256:
            raise ValueError("MFT package digest mismatch")
        package = "/var/cache/dsx/mft-"+args.mft_sha256+".deb"
        inside("install", "-d", "-m", "0700", "/var/cache/dsx")
        if inside("sh", "-c", 'test -f "$1" && echo present || echo absent', "check", package).strip() != b"present":
            remote("file", "push", args.mft_package, name+package)
        if inside("sha256sum", package).split()[0].decode() != args.mft_sha256:
            raise ValueError("transferred MFT package digest mismatch")
        inside("dpkg-deb", "-x", package, "/")
    if args.preserve_conntrack_size:
        configure_conntrack(tenant, inside)
    if args.software_ovs:
        inside("sh", "-ec", "if ! command -v ovs-vswitchd >/dev/null; then apt-get -qq update; "
               "DEBIAN_FRONTEND=noninteractive apt-get -qq install -y --no-install-recommends openvswitch-switch; fi")
        inside("sh", "-s", data=Path(__file__).with_name("configure_guestless_ovs.sh").read_bytes())
    if args.vendor_ovs_image or (args.bundled_runtime and args.project_hardware):
        host("python3", "-", name, args.fleet, args.vendor_ovs_image or "bundled",
             data=Path(__file__).with_name("guestless_ovs_runtime.py").read_bytes())
    if args.sf_plugin or args.bundled_runtime:
        if not args.cni_plugins:
            raise ValueError("--sf-plugin requires --cni-plugins for host-device")
        src = host("realpath", "-e", "--", args.cni_plugins + "/host-device").decode().strip()
        remote("file", "push", src, name+"/opt/cni/bin/host-device", "--mode", "0755")
        inside("install", "-d", "/usr/local/lib/dsx/cni")
        files = {"usr/local/lib/dsx/cni/ovs": Path(__file__).with_name("guestless_sf_cni.py").read_bytes()}
        if args.bundled_runtime:
            inside("test", "-x", "/usr/local/lib/dsx/device-plugin")
        else:
            files["usr/local/lib/dsx/device-plugin"] = Path(args.sf_plugin).read_bytes()
        inside("sh", "-ec", """
stage=$(mktemp -d /usr/local/lib/dsx/.install.XXXXXX)
trap 'rm -r "$stage"' EXIT
tar -C "$stage" -xf -
for file in usr/local/lib/dsx/cni/ovs usr/local/lib/dsx/device-plugin; do
    [ -f "$stage/$file" ] || continue
    chmod 755 "$stage/$file"
    mv "$stage/$file" "/$file"
done
""", data=archive(files))
    if args.hardware_probe_image:
        if args.worker_image and re.fullmatch(r"[0-9a-f]{64}", args.worker_image):
            record = json.loads(inside("cat", "/etc/devlab/hardware.json"))
            chassis = remote("config", "get", name, "user.dsx.chassis").decode().strip()
            if not re.fullmatch(r"[a-z][a-z0-9-]{0,53}", chassis):
                raise ValueError("invalid worker chassis label")
            parent = json.loads(remote("file", "pull", chassis + "-host-os/etc/devlab/hardware.json", "-"))
            identity = bound_dpu_identity(record, parent, chassis, serial)
        else:
            core = ["kubectl", "--kubeconfig", args.kubeconfig, "-n", args.core_namespace]
            routes = get(core, "cm", args.fleet)
            if routes["metadata"]["labels"].get("dante.nvidia.com/simulator-fleet") != args.fleet:
                raise ValueError("foreign simulator routes")
            identity, = [d for d in json.loads(routes["data"]["routes.json"])["identities"].values()
                         if d["serial"] == serial and d["kind"] == "bluefield-dpu"]
        if not name.endswith("-device-"+identity["mac"].replace(":", "-")):
            raise ValueError("route and worker DPU identity differ")
        if not args.nic_firmware:
            raise ValueError("specify the modeled NIC firmware version")
        trust = get([*tenant, "-n", args.dpf_namespace], "configmap", args.fleet+"-bootstrap-ca")
        if not trust or trust["metadata"].get("labels", {}).get(OWNER) != args.fleet:
            raise ValueError("missing fleet-owned DPU bootstrap CA")
        inside("sh", "-ec", "install -d -m 700 /var/lib/dsx; tar -C /var/lib/dsx -xf -",
               data=archive({"hardware.py": Path(__file__).with_name("guestless_hardware.py").read_bytes(),
                             "probe-site-ca.pem": trust["data"]["ca.crt"]}))
        print(inside("python3", "/var/lib/dsx/hardware.py", args.nic_firmware, args.hardware_probe_image,
                     data=json.dumps(identity).encode()).decode().strip(), flush=True)
        if args.project_hardware:
            if not re.fullmatch(r"[a-z0-9-]+", args.dpf_namespace):
                raise ValueError("invalid DPF namespace")
            inside("sh", "-ec", "cat > /usr/local/lib/dsx/.hbn-mount.tmp; chmod 755 /usr/local/lib/dsx/.hbn-mount.tmp; mv /usr/local/lib/dsx/.hbn-mount.tmp /usr/local/lib/dsx/hbn-mount",
                   data=Path(__file__).with_name("guestless_hbn_mount.sh").read_bytes())
            if args.fnn_software_forwarding:
                files = {name: Path(__file__).with_name(name).read_bytes()
                         for name in ("devlab_fnn.py", "devlab-neighmgr.conf")}
                inside("sh", "-ec", 'cd /usr/local/lib/dsx; dir=$(mktemp -d .fnn.XXXXXX); '
                       'trap \'rm -rf "$dir"\' EXIT; tar -xf - -C "$dir"; '
                       'mv "$dir/devlab-neighmgr.conf" .; mv "$dir/devlab_fnn.py" .',
                       data=archive(files))
            unit = f"""[Unit]
Description=Project modeled BlueField hardware into NICo discovery
After=containerd.service
Before=kubelet.service
StartLimitIntervalSec=0
[Service]
ExecStartPre=/usr/bin/python3 /var/lib/dsx/hardware.py restore
ExecStart=/usr/local/lib/dsx/device-plugin hardware-projection {args.dpf_namespace}
Restart=always
RestartSec=3
[Install]
WantedBy=multi-user.target
"""
            inside("sh", "-ec", "test -x /usr/local/lib/dsx/device-plugin; "
                   "tar -C /etc/systemd/system -xf -; systemctl daemon-reload; "
                   "systemctl enable dsx-guestless-hardware; systemctl restart dsx-guestless-hardware",
                   data=archive({"dsx-guestless-hardware.service": unit}))
    if args.hbn_host_prereqs:
        helper = Path(__file__).with_name("guestless_hbn_host.py").read_bytes()
        host("python3", "-", name, args.fleet, data=helper)
        # HBN chroots into this worker and runs sysctl through its normal PATH.
        inside("sh", "-ec", """
dst=/usr/local/sbin/sysctl
if [ -e "$dst" ] && ! grep -q 'guestless-hbn' "$dst"; then exit 1; fi
install -d /usr/local/sbin
tmp=$(mktemp /usr/local/sbin/.dsx-sysctl.XXXXXX)
cat > "$tmp"
chmod 755 "$tmp"
mv "$tmp" "$dst"
""", data=helper)
    machine_id = inside("cat", "/etc/machine-id").decode().strip()
    addr, = [v["local"] for v in json.loads(inside("ip", "-j", "-4", "addr", "show", "oob_net0"))[0]["addr_info"]]
    if args.flannel_peer_gateway:
        gateway = str(ipaddress.IPv4Address(args.flannel_peer_gateway))
        daemon = "kube-flannel-ds"
        ns = [*tenant, "-n", args.dpf_namespace]
        peer_addresses = []
        for pod in get(ns, "pod"):
            meta, spec = pod["metadata"], pod["spec"]
            if meta.get("deletionTimestamp") or not spec.get("hostNetwork") or not any(
                    o.get("kind") == "DaemonSet" and o["name"] == daemon for o in meta.get("ownerReferences", [])):
                continue
            peer = get(tenant, "node", spec["nodeName"])
            if OWNER in peer["metadata"].get("labels", {}):
                continue
            command = [*ns, "exec", meta["name"], "-c", "kube-flannel", "--", "ip", "-4", "route"]
            via = call(command, "get", gateway).split()
            if "via" in via or via[via.index("dev")+1] != "oob_net0":
                raise ValueError("Flannel gateway must be on the peer OOB link")
            peer_addresses.append(str(ipaddress.IPv4Address(via[via.index("src")+1])))
            dest = str(ipaddress.IPv4Address(addr)) + "/32"
            existing = call(command, "show", "exact", dest).split()
            expected = [addr, "via", gateway, "dev", "oob_net0"]
            if not existing:
                call(command, "add", dest, "via", gateway, "dev", "oob_net0")
            elif existing[:5] != expected:
                raise ValueError("peer has a conflicting route for the guestless VTEP")
        if peer_addresses:
            # VXLAN peers validate their remote VTEP addresses. Preserve this
            # worker's source before Incus masquerades other outbound traffic.
            table = "dsx_vtep_" + sha256((args.fleet+"/"+name).encode()).hexdigest()[:16]
            marker = "dsx guestless " + name
            candidates = json.loads(host("nft", "-j", "list", "tables"))["nftables"]
            existing_table = any(item.get("table", {}).get("name") == table for item in candidates)
            prefix = ""
            if existing_table:
                detail = json.loads(host("nft", "-j", "list", "table", "ip", table))["nftables"]
                if not any(item.get("table", {}).get("comment") == marker for item in detail):
                    raise ValueError("foreign VTEP source NAT table")
                prefix = f"delete table ip {table}\n"
            members = ", ".join(sorted(set(peer_addresses)))
            rules = (prefix + f'table ip {table} {{\n comment "{marker}"\n chain postrouting {{\n'
                     'type nat hook postrouting priority 90; policy accept;\n'
                     f'ip saddr {addr} ip daddr {{ {members} }} udp dport 8472 counter snat to {addr}\n'
                     '}\n}\n')
            host("nft", "-f", "-", data=rules.encode())
    def observed():
        # Incus rebuild preserves the instance UUID and DHCP lease. A retained
        # tenant Node can match both even when this rootfs has never joined.
        if not inside("sh", "-c", "test -s /etc/kubernetes/kubelet.conf && systemctl is-active --quiet kubelet && echo joined; exit 0").strip():
            return False
        status = (get(tenant, "node", name) or {}).get("status", {})
        info = status.get("nodeInfo", {})
        return (info.get("machineID") == machine_id and info.get("containerRuntimeVersion", "").startswith("containerd://")
                and any(a["type"] == "InternalIP" and a["address"] == addr for a in status.get("addresses", [])))

    # The DPF flannel DaemonSet installs the binary. The BFB normally supplies its configuration.
    # After DPF replaces a Node, Flannel can receive a new PodCIDR. Let
    # bridge CNI reconcile its gateway against the newly allocated subnet.
    primary = json.loads(flannel)
    primary["plugins"][0].setdefault("delegate", {})["forceAddress"] = True
    files = {"etc/cni/net.d/10-flannel.conflist": json.dumps(primary)}
    multus = "/etc/cni/net.d/00-dsx-multus.conf"
    previous = inside("sh", "-ec", 'if [ -f "$1" ]; then cat "$1"; fi', "read", multus)
    if previous:
        config = json.loads(previous)
        if (config["type"] != "multus" or config.get("binDir") != "/usr/local/lib/dsx/cni"
                or config["delegates"][0]["plugins"][0]["type"] != "flannel"):
            raise ValueError("unexpected worker Multus configuration")
        config["delegates"][0]["plugins"][0].setdefault("delegate", {})["forceAddress"] = True
        files[multus.lstrip("/")] = json.dumps(config)
    inside("sh", "-ec", """set -eu
dir=/etc/cni/net.d
mkdir -p "$dir"
stage=$(mktemp -d "$dir/.dsx-flannel.XXXXXX")
trap 'rm -r "$stage"' EXIT
tar -C "$stage" -xf -
for f in "$stage"/etc/cni/net.d/*; do mv -T "$f" "$dir/${f##*/}"; done
""", data=archive(files))
    if stock_join:
        for _ in range(90):
            dpu = get(["kubectl", "--kubeconfig", args.kubeconfig, "-n", args.dpf_namespace], "dpu", name)
            if not dpu or dpu["metadata"]["uid"] != uid or dpu["metadata"].get("deletionTimestamp"):
                raise ValueError("DPF device changed during kubeadm join")
            conditions = dpu.get("status", {}).get("agentStatus", {}).get("conditions", [])
            if any(c["type"] == "KubeletConfigured" and c["status"] == "True" for c in conditions) and observed():
                break
            time.sleep(2)
        else:
            raise RuntimeError(f"{name} did not finish its DPF kubeadm join")
    elif not observed():
        token_id, token_secret = secrets.token_hex(3), secrets.token_hex(8)
        scope = [*tenant, "-n", "kube-system"]
        secret = "bootstrap-token-"+token_id
        expiration = datetime.now(timezone.utc) + timedelta(minutes=10)
        call(scope, "create", "-f", "-", body={"apiVersion": "v1", "kind": "Secret",
             "metadata": {"name": secret, "labels": {OWNER: args.fleet}}, "type": "bootstrap.kubernetes.io/token",
             "stringData": {"token-id": token_id, "token-secret": token_secret, "expiration": expiration.isoformat(timespec="seconds"),
                            "usage-bootstrap-authentication": "true",
                            "auth-extra-groups": "system:bootstrappers:kubeadm:default-node-token"}})
        try:
            cfg = dict(kubelet, failSwapOn=False, rotateCertificates=True,
                       containerRuntimeEndpoint="unix:///run/containerd/containerd.sock")
            cfg["featureGates"] = {**(cfg.get("featureGates") or {}), "KubeletInUserNamespace": True}
            # Incus can renew oob_net0 with a different IPv4 lease on a BMC
            # power cycle. Let kubelet select its IPv4 default-route interface.
            node_ip = "0.0.0.0" if native else addr
            files = {"etc/kubernetes/bootstrap-kubelet.conf": kubeconfig(cluster, token_id+"."+token_secret),
                     "etc/kubernetes/pki/ca.crt": base64.b64decode(cluster["certificate-authority-data"]),
                     "var/lib/kubelet/config.yaml": json.dumps(cfg),
                     "etc/default/kubelet": f'KUBELET_EXTRA_ARGS="--node-ip={node_ip} --hostname-override={name}"\n'}
            inside("sh", "-ec", "umask 077; install -d /var/lib/kubelet /etc/kubernetes/pki; tar -C / -xf -; "
                   "systemctl restart containerd kubelet", data=archive(files))
            for _ in range(40):
                if observed():
                    break
                time.sleep(2)
            else:
                raise RuntimeError(f"{name} did not publish its kubelet identity and container runtime")
        finally:
            call(scope, "delete", "secret", secret, "--ignore-not-found")
    if pinned_native_image and not stock_join:
        inside("systemctl", "enable", "kubelet.service")
    # Release the bootstrap taint after the worker publishes its kubelet identity.
    release_bootstrap_taint(tenant, name, args.fleet, serial)
    if args.sf_plugin or args.bundled_runtime:
        # On a cold worker, the Multus DaemonSet shares the image pull queue with
        # the other DPF services before it can install its CNI configuration.
        try:
            inside("timeout", "900", "sh", "-ec", "until test -s /etc/cni/net.d/00-multus.conf; do sleep 2; done")
        except subprocess.CalledProcessError as error:
            if error.returncode != 124:
                raise
            raise TimeoutError(f"{name}: Multus did not install its CNI configuration within 15 minutes") from error
        inside("sh", "-s", data=Path(__file__).with_name("configure_guestless_sf.sh").read_bytes())
        if args.project_hardware:
            if args.preserve_conntrack_size:
                refresh_worker_kube_proxy(tenant, name)
            refresh_service_chain_controller(tenant, args.dpf_namespace, name, inside)
    if args.stock_forge_vip:
        configure_stock_forge(args, tenant, name, serial, host)
    print(f"{name} published containerd and kubelet identity at {addr}", flush=True)


def release_bootstrap_taint(tenant, name, fleet, serial):
    node = get(tenant, "node", name)
    owned = {"key": OWNER, "value": fleet, "effect": "NoSchedule"}
    for attempt in range(5):
        metadata = node["metadata"] if node else {}
        if (metadata.get("labels", {}).get(OWNER) != fleet
                or metadata.get("annotations", {}).get(SERIAL) != serial):
            raise ValueError(f"Node/{name} lost its fleet ownership or hardware identity")
        taints = node["spec"].get("taints", [])
        if owned not in taints:
            return
        # Guard only the fields being changed. Kubelet status updates also
        # change resourceVersion while the node is joining.
        path = f"/spec/taints/{taints.index(owned)}"
        patch = [
            {"op": "test", "path": "/metadata/uid", "value": metadata["uid"]},
            {"op": "test", "path": f"/metadata/labels/{OWNER.replace('/', '~1')}", "value": fleet},
            {"op": "test", "path": f"/metadata/annotations/{SERIAL.replace('/', '~1')}", "value": serial},
            {"op": "test", "path": path, "value": owned},
            {"op": "remove", "path": path},
        ]
        try:
            call(tenant, "patch", "node", name, "--type=json", "-p", json.dumps(patch))
            return
        except RuntimeError:
            current = get(tenant, "node", name)
            if (not current or current["metadata"]["uid"] != metadata["uid"]
                    or current["spec"].get("taints", []) == taints or attempt == 4):
                raise
            node = current


def replace_daemon_pod(scope, namespace, pod):
    meta = pod["metadata"]
    owner, = [r for r in meta["ownerReferences"] if r.get("controller")]
    daemon = get(scope, "daemonset", owner["name"]) if owner["kind"] == "DaemonSet" else None
    if not daemon or daemon["metadata"]["uid"] != owner["uid"]:
        raise ValueError(f"{namespace}/{meta['name']}: controlling DaemonSet changed")
    try:
        call(scope, "delete", "--raw", f"/api/v1/namespaces/{namespace}/pods/{meta['name']}", "-f", "-",
             body={"apiVersion": "v1", "kind": "DeleteOptions", "preconditions": {"uid": meta["uid"]}})
    except RuntimeError:
        current = get(scope, "pod", meta["name"])
        if current and current["metadata"]["uid"] == meta["uid"] and not current["metadata"].get("deletionTimestamp"):
            raise


def refresh_worker_kube_proxy(tenant, node):
    # A proxy already in backoff can take five minutes to retry its corrected
    # configuration. Restart only the opted-in worker's known conntrack failure.
    scope = [*tenant, "-n", "kube-system"]
    for pod in get(scope, "pods"):
        meta = pod["metadata"]
        if (pod["spec"].get("nodeName") != node or meta.get("deletionTimestamp")
                or meta.get("labels", {}).get("k8s-app") != "kube-proxy"):
            continue
        statuses = pod.get("status", {}).get("containerStatuses", [])
        if any(c["name"] == "kube-proxy" and c["state"].get("waiting", {}).get("reason") == "CrashLoopBackOff"
               for c in statuses):
            logs = call(scope, "logs", meta["name"], "-c", "kube-proxy", "--previous", "--tail=20")
            if "open /sys/module/nf_conntrack/parameters/hashsize: permission denied" in logs:
                replace_daemon_pod(scope, "kube-system", pod)


def refresh_service_chain_controller(tenant, namespace, node, inside):
    # A cold worker can schedule its stock SFC DaemonSet before the NRI plugin
    # registers. Recreate only an old container missing the switchdev view.
    expected = {f"/sys/devices/virtual/net/{name}/{attr}"
                for name in ["pf0hpf", *(f"pf0vf{i}" for i in range(14))]
                for attr in ("phys_port_name", "phys_switch_id")}
    replaced = None
    for _ in range(60):
        pods = [p for p in get([*tenant, "-n", namespace], "pods")
                if p["spec"].get("nodeName") == node and not p["metadata"].get("deletionTimestamp")
                and p["metadata"]["labels"].get("app") == "sfc-controller-node"
                and p["metadata"]["labels"].get("dpu.nvidia.com/component") == "sfc-controller"]
        if not pods:
            if replaced is None:
                return  # A later first launch gets the current projection.
            time.sleep(2)
            continue
        pod, = pods
        if not pod["spec"].get("hostNetwork") or not any(r.get("controller") and r["kind"] == "DaemonSet"
                                                         for r in pod["metadata"].get("ownerReferences", [])):
            raise ValueError("unexpected SFC controller workload")
        containers = json.loads(inside("crictl", "ps", "-a", "--label", "io.kubernetes.pod.uid="+pod["metadata"]["uid"],
                                       "--name", "^sfc-controller$", "-o", "json")).get("containers", [])
        if containers:
            container = max(containers, key=lambda c: int(c["createdAt"]))
            cid = container["id"]
            detail = json.loads(inside("crictl", "inspect", cid))
            if detail["status"]["labels"].get("io.kubernetes.pod.uid") != pod["metadata"]["uid"]:
                raise ValueError("SFC sandbox identity changed")
            mounted = expected.issubset(m["destination"] for m in detail["info"]["runtimeSpec"]["mounts"])
            if mounted:
                if container["state"] == "CONTAINER_RUNNING":
                    return
            elif replaced is None:
                replace_daemon_pod([*tenant, "-n", namespace], namespace, pod)
                replaced = cid
            elif cid != replaced:
                raise RuntimeError("replacement SFC container did not receive switchdev mounts")
        time.sleep(2)
    raise TimeoutError("SFC container did not receive its host port projection on "+node)


def configure_stock_forge(args, tenant, name, serial, host):
    vip = str(ipaddress.IPv4Address(args.stock_forge_vip))
    if not re.fullmatch(r"[A-Za-z0-9._-]+", serial):
        raise ValueError("invalid stock device serial")
    pods = get([*tenant, "-n", args.dpf_namespace], "pods")
    stock, = [p for p in pods if p["spec"].get("nodeName") == name and not p["metadata"].get("deletionTimestamp")
              and p["metadata"]["labels"].get("svc.dpu.nvidia.com/dpudeployment-service") == "carbide-dpu-agent"]
    init, = [c for c in stock["status"].get("initContainerStatuses", []) if c["name"] == "nico-dpu-agent-init"]
    if init.get("state", {}).get("terminated", {}).get("exitCode") != 0:
        raise ValueError("stock hardware discovery has not completed on "+name)
    host("incus", "exec", name, "--", "sh", "-ec",
         "systemctl is-active --quiet dsx-guestless-hardware && touch /var/lib/dsx/guestless-hardware/stock-forge")
    root = "/var/lib/dsx/forge-links/"+name
    unit_name = "dsx-forge-"+name+".service"
    opts = ["--node", name, "--fleet", args.fleet, "--serial", serial,
            "--namespace", args.core_namespace, "--dpf", args.dpf_namespace, "--vip", vip]
    if args.management_deployment_id:
        opts.extend(["--management-deployment-id", args.management_deployment_id])
    if any(not re.fullmatch(r"[A-Za-z0-9._-]+", word) for word in opts):
        raise ValueError("invalid service argument")
    unit = f"""[Unit]
Description=Stock agent TLS transport for {name}
After=network-online.target
StartLimitIntervalSec=0
[Service]
Environment=INCUS_PROJECT={args.incus_project}
ExecStart=/usr/bin/python3 {root}/relay.py {' '.join(opts)}
Restart=always
RestartSec=5
UMask=0077
[Install]
WantedBy=multi-user.target
"""
    host("install", "-d", "-m", "0700", root)
    host("tar", "-C", root, "-xf", "-", data=archive({
        "relay.py": Path(__file__).with_name("guestless_forge_link.py").read_bytes(), unit_name: unit}))
    host("install", "-m", "0644", root+"/"+unit_name, "/etc/systemd/system/"+unit_name)
    host("systemctl", "daemon-reload")
    host("systemctl", "enable", unit_name)
    host("systemctl", "restart", unit_name)


def publish_stock_forge(args, selected, tenant_url):
    core = ["kubectl", "--kubeconfig", args.kubeconfig, "-n", args.core_namespace]
    dep = get(core, "deployment", args.core_deployment)
    if dep["spec"]["template"]["metadata"]["labels"].get("dante.nvidia.com/simulator-fleet") != args.fleet:
        raise ValueError("foreign Core deployment")
    secret = get(core, "secret", args.fleet+"-node-access")
    conf = json.loads(base64.b64decode(secret["data"]["config.json"]))
    if (secret["metadata"].get("labels", {}).get(OWNER) != args.fleet or
            not conf["KubeletManaged"] or conf["Fleet"] != args.fleet or conf["Tenant"] != tenant_url):
        raise ValueError("fleet or tenant changed during stock handoff")
    changed = False
    for serial, name in selected:
        binding = conf["Devices"][serial]
        if binding["Name"] != name or binding["Cluster"] != args.cluster:
            raise ValueError("cannot delegate a foreign DPU")
        if not binding.get("stock_forge"):
            binding["stock_forge"] = True
            changed = True
    owners = sorted(s for s, d in conf["Devices"].items() if d.get("stock_forge"))
    annotation = "dsx.nvidia.com/stock-forge-owners"
    revision = sha256(json.dumps(owners).encode()).hexdigest()
    template = dep["spec"]["template"]
    patch_template = {"metadata": {"annotations": {annotation: revision}}}
    devlab, = [c for c in template["spec"]["containers"] if c["name"] in ("devlab", args.fleet+"-devlab")]
    if args.devlab_image and devlab["image"] != args.devlab_image:
        repo = devlab["image"].split("@")[0]
        if not re.fullmatch(re.escape(repo)+r"@sha256:[0-9a-f]{64}", args.devlab_image):
            raise ValueError("Devlab handoff requires a digest in the selected repository")
        patch_template["spec"] = {"containers": [{"name": devlab["name"], "image": args.devlab_image}]}
    if changed:
        patch = {"metadata": {"resourceVersion": secret["metadata"]["resourceVersion"]},
                 "data": {"config.json": base64.b64encode(json.dumps(conf).encode()).decode()}}
        # Never put private kubeconfig values or projected Secret contents on the command line.
        result = subprocess.run([*core, "patch", "secret", secret["metadata"]["name"], "--type=merge",
                                 "--patch-file=/dev/stdin"], input=json.dumps(patch).encode(), capture_output=True)
        if result.returncode:
            raise RuntimeError("failed to update the fleet's stock-agent owner")
    if template["metadata"].get("annotations", {}).get(annotation) != revision or "spec" in patch_template:
        call(core, "patch", "deployment", args.core_deployment, "--type=strategic", "-p", json.dumps({
            "metadata": {"resourceVersion": dep["metadata"]["resourceVersion"]}, "spec": {"template": patch_template}}))


def bootstrap_network(scope, require_multus):
    # host-local keys leases by CNI network name. The first pods and the later
    # Multus pods must allocate from the same store on each worker.
    config = get(scope, "cm", "multus-daemon-config")
    if config is not None:
        multus = json.loads(config["data"]["daemon-config.json"])
        if multus.get("type") != "multus" or not multus.get("delegates"):
            raise ValueError("expected a Multus primary delegate")
        primary = multus["delegates"][0]
    elif require_multus:
        raise ValueError("waiting for the DPF Multus configuration before worker bootstrap")
    else:
        primary = json.loads(get(scope, "cm", "kube-flannel-cfg")["data"]["cni-conf.json"])
    if not primary.get("name") or primary["plugins"][0]["type"] != "flannel":
        raise ValueError("expected a named primary Flannel network")
    return json.dumps(primary)


def main(args):
    cli = ["kubectl", "--kubeconfig", args.kubeconfig, "--request-timeout=15s"]
    binding = get([*cli, "-n", args.core_namespace], "secret", args.fleet+"-node-access")
    data = json.loads(base64.b64decode(binding["data"]["config.json"]))
    if (binding["metadata"]["labels"].get(OWNER) != args.fleet or data["Fleet"] != args.fleet or not data.get("KubeletManaged")
            or any(d["Cluster"] != args.cluster for d in data["Devices"].values())):
        raise ValueError("prepare kubelet-managed bindings for this fleet and tenant first")
    dpf = [*cli, "-n", args.dpf_namespace]
    with tempfile.TemporaryDirectory() as tmp, tenant_access(dpf, args.cluster, Path(tmp)/"tenant") as (tenant, cluster):
        if cluster["server"] != data["Tenant"]:
            raise ValueError("tenant endpoint changed")
        conf = yaml.safe_load(get([*tenant, "-n", "kube-system"], "cm", "kubelet-config")["data"]["kubelet"])
        flannel = bootstrap_network([*tenant, "-n", args.dpf_namespace], args.sf_plugin or args.bundled_runtime)
        selected = [(serial, d["Name"]) for serial, d in data["Devices"].items()
                    if not args.node or d["Name"] in args.node]
        names = {name for _, name in selected}
        if not selected or len(names) != len(selected) or (args.node and set(args.node) != names):
            raise ValueError("missing or duplicate fleet worker identity")

        # DPF starts its installation deadline independently for each native
        # device. Keep reboot/BFB waits outside the bounded enrollment queue.
        native_fleet = getattr(args, "local_incus", False) and re.fullmatch(
            r"[0-9a-f]{64}", args.worker_image or "")
        preparation = BoundedSemaphore(args.parallelism)
        enrollment = BoundedSemaphore(args.parallelism)

        def join(item):
            serial, name = item
            try:
                with ExitStack() as stack:
                    options = {"preparation": preparation,
                               "begin_enrollment": lambda: stack.enter_context(enrollment)} if native_fleet else {}
                    worker(args, tenant, cluster, name, serial, conf, flannel, **options)
            except Exception as error:
                raise RuntimeError(f"worker bootstrap failed for {name}") from error

        concurrent = len(selected) if native_fleet else args.parallelism
        with ThreadPoolExecutor(max_workers=concurrent) as pool:
            list(pool.map(join, selected))
        if args.stock_forge_vip:
            publish_stock_forge(args, selected, cluster["server"])


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    for arg in ("fleet", "cluster", "core-namespace", "dpf-namespace", "kubeconfig"):
        parser.add_argument("--"+arg, required=True)
    for arg in ("host", "key", "known-hosts"):
        parser.add_argument("--"+arg)
    parser.add_argument("--local-incus", action="store_true", help="Run inside the deploy task's authenticated Incus host session")
    parser.add_argument("--preserve-conntrack-size", action="store_true", help="Set tenant kube-proxy to preserve the kernel conntrack table size in user namespaces")
    parser.add_argument("--incus-project", choices=["dsx-os-sim", "default"], default="dsx-os-sim", help="Incus project for the workshop workers")
    parser.add_argument("--worker-image", help="Prepared DPU OS Incus fingerprint or pinned OCI worker image to provision before joining")
    parser.add_argument("--cni-plugins", help="Directory of matching CNI binaries on the worker host")
    parser.add_argument("--http-registry", help="Host:port of the selected development HTTP image registry")
    parser.add_argument("--http-registry-endpoint", help="Worker-reachable host:port when image references use a host-local registry alias")
    parser.add_argument("--flannel-peer-gateway", help="OOB gateway routing the Incus VTEP addresses for existing Flannel peers")
    parser.add_argument("--management-deployment-id", help="UUID of the Devlab management instance hosting NICo Core")
    parser.add_argument("--stock-forge-vip", help="Transfer Forge ownership to qualified stock agents and relay this site API VIP over their original TLS connections")
    parser.add_argument("--devlab-image", help="Qualified Devlab digest supporting per-device stock Forge ownership")
    parser.add_argument("--core-deployment", default="nico-api", help="Core deployment containing the fleet Devlab runtime")
    parser.add_argument("--parallelism", type=int, default=4, help="Concurrent worker bootstraps (1-32, default 4)")
    parser.add_argument("--node", action="append", help="Configure only this fleet-bound tenant worker")
    parser.add_argument("--fnn-software-forwarding", action="store_true",
                        help="Use HBN software forwarding on the selected worker's IPv4 FNN host PF")
    parser.add_argument("--hbn-host-prereqs", action="store_true", help="Apply the HBN kernel settings on the selected Linux host and expose read-only values to this worker")
    parser.add_argument("--project-hardware", action="store_true", help="Install the qualified hardware inputs for stock tenant agent init containers")
    parser.add_argument("--hardware-probe-image", help="Digest of the stock NICo agent on the selected worker")
    parser.add_argument("--nic-firmware", help="NIC firmware from the selected simulator inventory")
    parser.add_argument("--bundled-runtime", action="store_true", help="Use the device plugin and vendor OVS packaged in the Devlab worker image")
    parser.add_argument("--sf-plugin", help="Worker-architecture guestless-sf device plugin binary")
    parser.add_argument("--software-ovs", action="store_true", help="Install and start an isolated userspace OVS datapath")
    parser.add_argument("--vendor-ovs-image", help="Immutable Docker image ID of the ARM64 guestless-ovs runtime on the worker host")
    parser.add_argument("--mft-package", help="Selected MFT .deb on the worker host")
    parser.add_argument("--mft-sha256", help="Expected SHA256 of the MFT package")
    args = parser.parse_args()
    if args.local_incus:
        if args.host or args.key or args.known_hosts or args.stock_forge_vip:
            parser.error("--local-incus expects direct registration in the existing host session")
    elif not all((args.host, args.key, args.known_hosts)):
        parser.error("provide --host, --key and --known-hosts for remote Incus")
    if not 1 <= args.parallelism <= 32:
        parser.error("--parallelism must be between 1 and 32")
    if args.bundled_runtime and (not args.worker_image or not args.cni_plugins or not args.software_ovs or args.sf_plugin or args.vendor_ovs_image):
        parser.error("--bundled-runtime requires --worker-image, --software-ovs and --cni-plugins and supplies its own SF plugin and vendor OVS")
    if args.fnn_software_forwarding and not (len(args.node or []) == 1 and args.bundled_runtime and args.project_hardware and args.hbn_host_prereqs):
        parser.error("--fnn-software-forwarding requires --node, --bundled-runtime, --project-hardware and --hbn-host-prereqs")
    if args.bundled_runtime and args.project_hardware and not args.hbn_host_prereqs:
        parser.error("bundled hardware projection requires --hbn-host-prereqs")
    if args.project_hardware and not (args.hardware_probe_image and (args.sf_plugin or args.bundled_runtime)):
        parser.error("--project-hardware requires --hardware-probe-image and --sf-plugin or --bundled-runtime")
    if args.vendor_ovs_image and not (args.software_ovs and args.hbn_host_prereqs and args.project_hardware):
        parser.error("--vendor-ovs-image requires --software-ovs, --hbn-host-prereqs and --project-hardware")
    main(args)
