#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Create an unprivileged Incus system container for a tenant kubelet on the selected Linux host."""
import argparse
import base64
import fcntl
from hashlib import sha256
import json
import os
from pathlib import Path
import re
import subprocess
import tarfile
import tempfile
import time


def run(*args, data=None):
    return subprocess.check_output(args, input=data)


def incus(*args):
    if args[0] in ("storage", "network", "image"):
        args = ("--project", "default", *args)
    return run("incus", *args).decode().strip()


def records(resource):
    return json.loads(incus(resource, "list", "--format", "json"))


def ensure_fleet_resource(resource, scope, fleet, args):
    marker = "user.dsx.fleet"
    try:
        owner = incus(resource, "get", scope, marker)
    except subprocess.CalledProcessError:
        # Confirm absence before creating anything after a failed scoped read.
        current = next((item for item in records(resource) if item["name"] == scope), None)
        if current is None:
            incus(resource, "create", scope, *args, marker + "=" + fleet)
            return
        owner = current.get("config", {}).get(marker)
    if owner != fleet:
        raise ValueError(f"foreign {resource}/{scope}")


def worker_image(image):
    if not re.fullmatch(r"[a-zA-Z0-9./:_-]+@sha256:[0-9a-f]{64}", image):
        raise ValueError("worker image requires a repository and digest")
    digest = image[-64:]
    # Incus 7 limits aliases to 64 characters. Base32 retains every digest bit.
    alias = "dsx-kubelet-" + base64.b32encode(bytes.fromhex(digest)).decode().rstrip("=").lower()
    legacy = "dsx-kubelet-" + digest
    for item in records("image"):
        for entry in item["aliases"]:
            if entry["name"] in (alias, legacy):
                if item["properties"].get("dsx.source") != image:
                    raise ValueError("worker image alias belongs to another source")
                return entry["name"]
    run("docker", "pull", image)
    arch = run("docker", "image", "inspect", "--format", "{{.Architecture}}", image).decode().strip()
    arch = {"arm64": "aarch64", "amd64": "x86_64"}[arch]
    with tempfile.TemporaryDirectory() as tmp:
        root = Path(tmp)
        meta = root / "metadata.yaml"
        meta.write_text(json.dumps({"architecture": arch, "creation_date": int(time.time()),
                                    "properties": {"dsx.source": image}}))
        with tarfile.open(root / "meta.tar", "w") as output:
            output.add(meta, arcname="metadata.yaml")
        cid = run("docker", "create", image).decode().strip()
        try:
            run("docker", "export", "--output", str(root / "root.tar"), cid)
        finally:
            run("docker", "rm", "-v", cid)
        incus("image", "import", str(root / "meta.tar"), str(root / "root.tar"), "--alias", alias)
    return alias


def disable_forge_relay(fleet, name):
    # A rebuilt native agent contacts the site itself. An old host service
    # would redirect its connection when the previous workshop pod reappears.
    unit = "dsx-forge-" + name + ".service"
    path = Path("/etc/systemd/system") / unit
    if not path.exists():
        return
    root = Path("/var/lib/dsx/forge-links") / name
    reference = root / unit
    if path.is_symlink() or reference.is_symlink() or path.read_bytes() != reference.read_bytes():
        raise ValueError("unrecognized retained Forge service for " + name)
    expected = "ExecStart=/usr/bin/python3 " + str(root/"relay.py") + " --node " + name + " --fleet " + fleet + " "
    if not any(line.startswith(expected) for line in path.read_text().splitlines()):
        raise ValueError("retained Forge relay belongs to another worker")
    run("systemctl", "disable", "--now", unit)


def provision(fleet, name, image, cni_plugins, registry, registry_endpoint=None):
    if not re.fullmatch(r"[a-z0-9][a-z0-9-]{0,61}[a-z0-9]", fleet) or not re.fullmatch(r"node-(?:[0-9a-f]{2}-){5}[0-9a-f]{2}-device-(?:[0-9a-f]{2}-){5}[0-9a-f]{2}", name):
        raise ValueError("invalid fleet or DPF node name")
    if registry_endpoint and not registry:
        raise ValueError("a registry endpoint requires the image reference's registry")
    endpoint = registry_endpoint or registry
    for authority in (registry, endpoint):
        if authority and not re.fullmatch(r"[a-zA-Z0-9.-]+:[0-9]{1,5}", authority):
            raise ValueError("expected an explicit registry host:port")
    native = re.fullmatch(r"[0-9a-f]{64}", image) is not None
    # Independent workers share one Incus image, pool and bridge.
    with open("/run/lock/dsx-devlab-incus.lock", "a") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX)
        alias = image if native else worker_image(image)
        scope = "dsx" + sha256(fleet.encode()).hexdigest()[:9]
        marker = "user.dsx.fleet"
        for resource, args in [("storage", ["dir"]), ("network", ["ipv4.address=auto", "ipv4.nat=true", "ipv6.address=none"])]:
            ensure_fleet_resource(resource, scope, fleet, args)
    existing = json.loads(incus("list", name, "--format", "json"))
    if existing:
        obj, = existing
        cfg = obj["config"]
        source_key = "volatile.base_image" if native else "image.dsx.source"
        if obj["name"] != name or cfg.get(marker) != fleet or cfg.get(source_key) != image:
            raise ValueError("existing worker identity or image differs")
        if native:
            digest = cfg.get("user.dsx.hardware-sha256", "")
            binding = obj["devices"].get("devlab-hardware-json", {})
            if (cfg.get("user.dsx.role") != "dpu-os" or not re.fullmatch(r"[0-9a-f]{64}", digest)
                    or binding.get("readonly") != "true" or binding.get("path") != "/etc/devlab/hardware.json"
                    or Path(binding.get("source", "")).parent.name != digest
                    or sha256(Path(binding["source"]).read_bytes()).hexdigest() != digest):
                raise ValueError("await live hardware initialization for " + name)
            disable_forge_relay(fleet, name)
    elif native:
        raise ValueError("await chassis preparation of the pinned DPU OS for " + name)
    else:
        incus("init", alias, name, "--no-profiles", "--storage", scope, "--network", scope,
              "-c", marker+"="+fleet, "-c", "security.privileged=false", "-c", "security.nesting=true",
              "-c", "security.syscalls.intercept.mknod=true", "-c", "security.syscalls.intercept.setxattr=true",
              "-c", "limits.memory=10GiB", "-c", "limits.cpu=4")
    # The tenant flannel DaemonSet selects the DPU out-of-band link by name.
    if incus("config", "device", "get", name, "eth0", "name") != "oob_net0":
        if incus("list", name, "--format", "csv", "-c", "s") == "RUNNING":
            incus("stop", name)
        incus("config", "device", "set", name, "eth0", "name=oob_net0")
    if incus("list", name, "--format", "csv", "-c", "s") != "RUNNING":
        incus("start", name)
    if native and incus("exec", name, "--", "hostname") != name:
        run("incus", "exec", name, "--", "sh", "-ec", 'printf "%s\n" "$1" > /etc/hostname; hostname "$1"', "set-hostname", name)
    machine = incus("config", "get", name, "volatile.uuid").replace("-", "")
    if not re.fullmatch(r"[0-9a-f]{32}", machine):
        raise ValueError("Incus worker UUID is unavailable")
    if incus("exec", name, "--", "cat", "/etc/machine-id") != machine:
        run("incus", "exec", name, "--", "sh", "-ec", "cat > /etc/machine-id", data=(machine+"\n").encode())
    run("incus", "exec", name, "--", "sh", "-ec", """
[ ! -f /usr/share/devlab/stock-kubeadm ] || exit 0
install -d /etc/systemd/network
printf '[Match]\\nName=oob_net0\\n[Network]\\nDHCP=ipv4\\n' > /etc/systemd/network/10-dsx-worker.network
sed -i 's/restrict_oom_score_adj = false/restrict_oom_score_adj = true/; /base_runtime_spec = .*cri-base.json/d' /etc/containerd/config.toml
systemctl unmask systemd-networkd.service
systemctl enable --now systemd-networkd.service
for attempt in $(seq 1 90); do
    gateway=$(ip -4 route show default dev oob_net0 | awk '$1 == "default" && $2 == "via" {print $3; exit}')
    [ -z "$gateway" ] || break
    # A newly started networkd may still be installing its first DHCP lease.
    if [ "$attempt" = 30 ]; then systemctl restart systemd-networkd; fi
    sleep 1
done
if [ -z "$gateway" ]; then
    echo "Timed out waiting for the DHCP gateway on oob_net0" >&2
    ip -4 route show dev oob_net0 >&2
    exit 1
fi
printf 'nameserver %s\\n' "$gateway" > /etc/resolv.conf
""")
    if cni_plugins:
        for binary in ("bridge", "bandwidth", "firewall", "tuning"):
            path = (Path(cni_plugins) / binary).resolve(strict=True)
            run("incus", "file", "push", str(path), name+"/opt/cni/bin/"+binary, "--mode", "0755")
    if registry:
        script = '''
set -eu
dir=/etc/containerd/certs.d/$1
mkdir -p "$dir"
staged=$(mktemp "$dir/.hosts.XXXXXXXX")
cat > "$staged"
mv "$staged" "$dir/hosts.toml"
if ! grep -q config_path /etc/containerd/config.toml; then
    printf '\\n[plugins."io.containerd.grpc.v1.cri".registry]\\n  config_path = "/etc/containerd/certs.d"\\n' >> /etc/containerd/config.toml
    systemctl restart containerd
fi
'''
        config = f'server = "http://{endpoint}"\n[host."http://{endpoint}"]\n  capabilities = ["pull", "resolve"]\n'
        run("incus", "exec", name, "--", "sh", "-ec", script, "registry", registry, data=config.encode())
    print(name, flush=True)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--fleet", required=True)
    parser.add_argument("--node", required=True)
    parser.add_argument("--image", required=True)
    parser.add_argument("--cni-plugins", help="Host directory containing the deployed CNI binaries")
    parser.add_argument("--http-registry", help="Explicit HTTP registry serving tenant images")
    parser.add_argument("--http-registry-endpoint", help="Worker-reachable host:port for that same registry")
    args = parser.parse_args()
    os.environ.setdefault("INCUS_PROJECT", "dsx-os-sim")
    provision(args.fleet, args.node, args.image, args.cni_plugins, args.http_registry, args.http_registry_endpoint)
