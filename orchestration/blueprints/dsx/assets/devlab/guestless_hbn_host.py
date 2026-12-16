#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Prepare the Linux host settings the released HBN 3.4 init container requires."""
import fcntl
import json
import os
from pathlib import Path
import subprocess
import sys

SOCKETS = {"rmem_max": 134217728, "wmem_max": 134217728,
           "rmem_default": 67108864, "wmem_default": 67108864, "netdev_max_backlog": 10000}
NEIGH = {"base_reachable_time_ms": 60000, "gc_thresh2": 80000, "gc_thresh3": 120000, "locktime": 10}
POLICY = {**{"net.core."+k: v for k, v in SOCKETS.items()},
          **{f"net.{family}.neigh.default.{k}": v for family in ("ipv4", "ipv6") for k, v in NEIGH.items()}}
MODULES = ("ebtable_filter", "ebtables", "iptable_mangle", "iptable_nat", "iptable_filter", "ip_tables",
           "ip6table_nat", "ip6table_mangle", "ip6table_filter", "ip6_tables")


def worker_sysctl():
    # Other sysctl calls use the worker kernel interface directly.
    args = sys.argv[1:]
    key, sep, value = args[-1].partition("=") if args else ("", "", "")
    if args[:1] != ["-w"] or len(args) != 2 or not sep or key not in POLICY:
        os.execv("/usr/sbin/sysctl", ["sysctl", *args])
    if value != str(POLICY[key]):
        sys.exit("unexpected HBN sysctl value for "+key)
    observed = Path("/var/lib/dsx/hbn-kernel", key).read_text().strip()
    is_socket_limit = key in ("net.core.rmem_max", "net.core.wmem_max")
    if observed != value and not (is_socket_limit and int(observed) >= int(value)):
        sys.exit("host kernel did not apply "+key)
    path = Path("/proc/sys", key.replace(".", "/"))
    if path.exists() and path.read_text().strip() != observed:
        subprocess.run(["/usr/sbin/sysctl", "-w", f"{key}={observed}"], check=True)
    if ".neigh.default." in key and key.rsplit(".", 1)[1] in ("locktime", "base_reachable_time_ms"):
        for target in path.parent.parent.glob("*/"+path.name):
            if target.parent.name != "default" and target.read_text().strip() != value:
                target.write_text(value)
    print(f"{key} = {observed}")


def configure(node, fleet):
    def incus(*args):
        return subprocess.check_output(["incus", *args], text=True).strip()
    if incus("config", "get", node, "user.dsx.fleet") != fleet:
        raise ValueError("Incus fleet ownership mismatch")
    devices = json.loads(incus("list", node, "--format", "json"))[0]["devices"]
    paths = [(f"dsx-hbn-{i}", "/proc/sys/"+key.replace(".", "/"), "/var/lib/dsx/hbn-kernel/"+key)
             for i, key in enumerate(POLICY)]
    modules = "/lib/modules/"+os.uname().release
    # LXC refuses to follow a guest symlink while mounting a stopped container.
    lib = incus("exec", node, "--", "readlink", "-f", "/lib")
    if lib not in ("/lib", "/usr/lib"):
        raise ValueError("unexpected worker library directory " + lib)
    paths.append(("dsx-hbn-modules", modules, lib + "/modules/" + os.uname().release))
    for name, source, target in paths:
        config = {"type": "disk", "source": source, "path": target, "readonly": "true"}
        if name in devices:
            old_path = modules if name == "dsx-hbn-modules" else "/run/dsx-hbn-kernel/" + Path(target).name
            if old_path != target and devices[name] == {**config, "path": old_path}:
                incus("config", "device", "set", node, name, "path=" + target)
            elif any(devices[name].get(k) != v for k, v in config.items()):
                raise ValueError("conflicting Incus device "+name)
        else:
            incus("config", "device", "add", node, name, "disk", "source="+source, "path="+target, "readonly=true")

    root = Path("/var/lib/dsx/guestless-hbn")
    root.mkdir(mode=0o700, parents=True, exist_ok=True)
    with (root / "lock").open("a") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX)
        before = {k: Path("/proc/sys", k.replace(".", "/")).read_text().strip() for k in POLICY}
        snapshot = root / "kernel-before.json"
        if not snapshot.exists():
            temporary = snapshot.with_suffix(".tmp")
            temporary.write_text(json.dumps(before))
            temporary.replace(snapshot)
        for module in MODULES:
            subprocess.run(["modprobe", module], check=True)
        written = []
        try:
            vendor = subprocess.run(["incus", "exec", node, "--", "test", "-f", "/usr/local/lib/dsx/netlink.so"]).returncode == 0
            for key, value in POLICY.items():
                if key in ("net.core.rmem_max", "net.core.wmem_max"):
                    value = max(int(before[key]), 600 * 1024**2 if vendor else value)
                path = Path("/proc/sys", key.replace(".", "/"))
                if before[key] != str(value):
                    path.write_text(str(value))
                    written.append(key)
        except Exception:
            for key in reversed(written):
                Path("/proc/sys", key.replace(".", "/")).write_text(before[key])
            raise



if __name__ == "__main__":
    if Path(sys.argv[0]).name == "sysctl":
        worker_sysctl()
    else:
        configure(*sys.argv[1:])
