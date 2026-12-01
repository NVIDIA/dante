#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Relay the stock agent's original TLS connection using its enrolled Forge source address."""
import argparse
import asyncio
import errno
import ipaddress
import json
import os
from pathlib import Path
import socket
import subprocess
import urllib.request
from uuid import UUID

LISTEN = 18079
CORE = 1079


def output(*cmd):
    return subprocess.check_output(cmd, timeout=12, text=True).strip()


def core_runtime(deployment_id):
    if deployment_id is None:
        return ["microk8s", "kubectl"], ["microk8s", "ctr"], Path("/proc")
    folder = Path("/var/lib/dsx-mirage-management") / str(UUID(deployment_id))
    record = json.loads((folder / "state.json").read_bytes())
    instance = json.loads(output("incus", "query", "/1.0/instances/dsx-management?project=default&recursion=1"))
    if (record["id"] != deployment_id or record["phase"] != "ready" or
            not record["token"] or instance["config"].get("user.dsx.management") != record["token"] or
            not record["instance_id"] or instance["config"].get("volatile.uuid") != record["instance_id"]):
        raise ValueError("management instance ownership changed")
    pid = int(instance["state"]["pid"])
    if pid <= 0:
        raise ValueError("management instance must be running")
    return ([str(folder / "bin/kubectl"), "--kubeconfig", str(folder / "kubeconfig")],
            ["incus", "--project", "default", "exec", "dsx-management", "--", "/snap/bin/microk8s", "ctr"],
            Path(f"/proc/{pid}/root/proc"))


def snapshot(args):
    node, = json.loads(output("incus", "list", args.node, "--format=json"))
    if node["name"] != args.node or node["config"].get("user.dsx.fleet") != args.fleet:
        raise ValueError("foreign worker")
    inside = ["incus", "exec", args.node, "--", "crictl"]
    stock, = [p for p in json.loads(output(*inside, "pods", "--state", "Ready", "-o", "json"))["items"]
              if p["metadata"]["namespace"] == args.dpf and
              p["labels"].get("svc.dpu.nvidia.com/dpudeployment-service") == "carbide-dpu-agent" and
              p["labels"].get("app.kubernetes.io/name") == "nico-dpu-agent"]
    sandbox = json.loads(output(*inside, "inspectp", stock["id"]))["info"]
    path, = [n["path"] for n in sandbox["runtimeSpec"]["linux"]["namespaces"] if n["type"] == "network"]
    if Path(path).parent != Path("/var/run/netns"):
        raise ValueError("stock Pod requires a private pod network namespace")
    kubectl, ctr, proc = core_runtime(args.management_deployment_id)
    objects = json.loads(output(*kubectl, "-n", args.namespace, "get", "pods",
                                "-l", "dante.nvidia.com/simulator-fleet="+args.fleet, "-o", "json"))["items"]
    core, = [p for p in objects if not p["metadata"].get("deletionTimestamp") and any(
        c["name"] == "nico-api" for c in p["spec"]["containers"])]
    cid, = [c["containerID"].split("://")[1] for c in core["status"]["containerStatuses"] if c["name"] == "nico-api"]
    tasks = output(*ctr, "tasks", "list")
    pid, = [row.split()[1] for row in tasks.splitlines() if row.split()[0] == cid and row.split()[2] == "RUNNING"]
    return (core["metadata"]["uid"], stock["id"], str(proc / str(int(pid)) / "ns/net"),
            f'/proc/{node["state"]["pid"]}/root/run/netns/{Path(path).name}')


def enter(fd):
    os.setns(fd, os.CLONE_NEWNET)


async def run(args):
    state = snapshot(args)
    host = os.open("/proc/self/ns/net", os.O_RDONLY)
    core = os.open(state[2], os.O_RDONLY)
    pod = os.open(state[3], os.O_RDONLY)
    if len({os.fstat(f).st_ino for f in (host, core, pod)}) != 3:
        raise ValueError("expected three separate network namespaces")
    rule = ["OUTPUT", "-p", "tcp", "-d", str(args.vip), "--dport", "443", "-m", "comment",
            "--comment", "dsx-"+args.node, "-j", "REDIRECT", "--to-ports", str(LISTEN)]
    def redirect(action):
        return subprocess.run(["iptables", "-w", "3", "-t", "nat", action, *rule], capture_output=True).returncode
    def owner():
        # Requests originate inside the selected Core pod's own network namespace.
        with urllib.request.urlopen("http://127.0.0.1:8093/status", timeout=3) as response:
            sessions = json.load(response)["data"]["sessions"]
        session, = [s for s in sessions if s.get("serial") == args.serial and s.get("role") == "dpu"]
        if not session.get("stock_forge") or session["session_stage"] != "succeeded" or not session.get("machine_id"):
            raise ValueError("Mirage has not released Forge ownership for "+args.serial)
        return str(ipaddress.IPv4Address(session["source_ip"]))
    listener = None
    active = set()
    try:
        enter(core)
        source = owner()
        enter(pod)
        listener = socket.socket()
        listener.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
        listener.bind(("127.0.0.1", LISTEN))
        listener.setblocking(False)
        if redirect("-C") and redirect("-A"):
            raise RuntimeError("failed to route the stock agent's Forge endpoint")
        enter(core)
        async def relay(reader, writer):
            task = asyncio.current_task()
            active.add(task)
            remote = None
            try:
                peer, remote = await asyncio.wait_for(asyncio.open_connection(
                    "127.0.0.1", CORE, local_addr=(source, 0)), timeout=5)
                async def copy(src, dst):
                    while data := await src.read(65536):
                        dst.write(data)
                        await dst.drain()
                    try:
                        dst.write_eof()
                    except OSError as exc:
                        if exc.errno not in (errno.ENOTCONN, errno.EPIPE, errno.ECONNRESET):
                            raise
                async with asyncio.TaskGroup() as group:
                    group.create_task(copy(reader, remote))
                    group.create_task(copy(peer, writer))
            finally:
                for side in (remote, writer):
                    if side:
                        side.close()
                active.discard(task)
        async with await asyncio.start_server(relay, sock=listener):
            output("incus", "exec", args.node, "--", "sh", "-ec",
                   'install -d -m 0700 /run/dsx-forge; printf "%s" "$1" > /run/dsx-forge/.new; '
                   'mv /run/dsx-forge/.new /run/dsx-forge/sandbox', "relay", state[1])
            print("Forge transport active for", args.node, args.serial, source, "sandbox", state[1], flush=True)
            while True:
                await asyncio.sleep(10)
                # The event loop must stay in the Core namespace to open upstream sockets.
                if owner() != source:
                    raise ValueError("Forge source ownership changed")
                enter(host)
                try:
                    if snapshot(args) != state:
                        raise ValueError("pod identity changed")
                finally:
                    enter(core)
    finally:
        for task in active:
            task.cancel()
        if listener:
            listener.close()
        # Keep the VIP pinned to loopback across relay restarts. The namespace
        # and its redirect disappear together when containerd removes the Pod.
        enter(host)
        for fd in (pod, core, host):
            os.close(fd)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    for key in ("node", "fleet", "serial", "namespace", "dpf"):
        parser.add_argument("--"+key, required=True)
    parser.add_argument("--vip", type=ipaddress.IPv4Address, required=True)
    parser.add_argument("--management-deployment-id")
    asyncio.run(run(parser.parse_args()))
