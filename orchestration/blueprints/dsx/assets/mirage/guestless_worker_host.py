#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Create an unprivileged Incus system container for a tenant kubelet on the selected Linux host."""
import argparse
import fcntl
from hashlib import sha256
import json
from pathlib import Path
import re
import subprocess
import tarfile
import tempfile
import time


def run(*args, data=None):
    return subprocess.check_output(args, input=data)


def incus(*args):
    return run("incus", *args).decode().strip()


def records(resource):
    return json.loads(incus(resource, "list", "--format", "json"))


def worker_image(image):
    if not re.fullmatch(r"[a-zA-Z0-9./:_-]+@sha256:[0-9a-f]{64}", image):
        raise ValueError("worker image requires a repository and digest")
    alias = "dsx-kubelet-" + image[-64:]
    for item in records("image"):
        if any(a["name"] == alias for a in item["aliases"]):
            if item["properties"].get("dsx.source") != image:
                raise ValueError("worker image alias belongs to another source")
            return alias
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


def provision(fleet, name, image, cni_plugins, registry, registry_endpoint=None):
    if not re.fullmatch(r"[a-z0-9][a-z0-9-]{0,61}[a-z0-9]", fleet) or not re.fullmatch(r"node-(?:[0-9a-f]{2}-){5}[0-9a-f]{2}-device-(?:[0-9a-f]{2}-){5}[0-9a-f]{2}", name):
        raise ValueError("invalid fleet or DPF node name")
    if registry_endpoint and not registry:
        raise ValueError("a registry endpoint requires the image reference's registry")
    endpoint = registry_endpoint or registry
    for authority in (registry, endpoint):
        if authority and not re.fullmatch(r"[a-zA-Z0-9.-]+:[0-9]{1,5}", authority):
            raise ValueError("expected an explicit registry host:port")
    # Independent workers share one Incus image alias, pool and bridge.
    with open("/run/lock/dsx-mirage-incus.lock", "a") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX)
        alias = worker_image(image)
        scope = "dsx" + sha256(fleet.encode()).hexdigest()[:9]
        marker = "user.dsx.fleet"
        for resource, args in [("storage", ["dir"]), ("network", ["ipv4.address=auto", "ipv4.nat=true", "ipv6.address=none"])]:
            current = next((r for r in records(resource) if r["name"] == scope), None)
            if current is None:
                incus(resource, "create", scope, *args, marker+"="+fleet)
            elif current.get("config", {}).get(marker) != fleet:
                raise ValueError(f"foreign {resource}/{scope}")
    existing = json.loads(incus("list", name, "--format", "json"))
    if existing:
        obj, = existing
        if obj["name"] != name or obj["config"].get(marker) != fleet or obj["config"].get("image.dsx.source") != image:
            raise ValueError("existing worker identity or image differs")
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
    machine = incus("config", "get", name, "volatile.uuid").replace("-", "")
    if not re.fullmatch(r"[0-9a-f]{32}", machine):
        raise ValueError("Incus worker UUID is unavailable")
    if incus("exec", name, "--", "cat", "/etc/machine-id") != machine:
        run("incus", "exec", name, "--", "sh", "-ec", "cat > /etc/machine-id", data=(machine+"\n").encode())
    run("incus", "exec", name, "--", "sh", "-ec", """
install -d /etc/systemd/network
printf '[Match]\\nName=oob_net0\\n[Network]\\nDHCP=ipv4\\n' > /etc/systemd/network/10-dsx-worker.network
sed -i 's/restrict_oom_score_adj = false/restrict_oom_score_adj = true/; /base_runtime_spec = .*cri-base.json/d' /etc/containerd/config.toml
systemctl unmask systemd-networkd.service
systemctl enable --now systemd-networkd.service
if ! ip -4 route show default dev oob_net0 | grep -q via; then systemctl restart systemd-networkd; fi
for i in $(seq 1 30); do ip -4 route show default | grep -q via && break; sleep 1; done
gateway=$(ip -4 route show default dev oob_net0 | awk 'NR == 1 {print $3}')
test -n "$gateway"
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
    provision(args.fleet, args.node, args.image, args.cni_plugins, args.http_registry, args.http_registry_endpoint)
