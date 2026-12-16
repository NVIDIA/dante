# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Apply successful Devlab Redfish system resets to their paired Incus OS."""
import concurrent.futures
import fcntl
import json
import os
from pathlib import Path
import subprocess
import sys
import time
from uuid import UUID


def command(*args):
    if args[:2] == ("incus", "query"):
        args = (*args[:2], args[2] + "?project=" + os.environ.get("INCUS_PROJECT", "default"))
    return subprocess.check_output(args, text=True, timeout=40).strip()


def apply(fleet, target, record):
    name, serial, role, chassis = target
    if record.get("serial") != serial:
        raise ValueError("power receipt identity changed")
    apply_power(fleet, name, role, chassis, record)


def apply_power(fleet, name, role, chassis, record, tenant_only=False):
    data = json.loads(command("incus", "query", "/1.0/instances/" + name))
    config = data["config"]
    if (data["type"] != "container" or config.get("user.dsx.fleet") != fleet
            or config.get("user.dsx.chassis") != chassis or config.get("user.dsx.role") != role):
        raise ValueError("power target identity changed: " + name)
    if tenant_only and not config.get("user.dsx.tenant-instance"):
        return
    marker = "user.dsx.power-receipt"
    at = record["at"]
    previous = int(config.get(marker, "0"))
    if not isinstance(at, int) or at <= previous:
        return
    action = record["action"]
    if action not in {"On", "ForceOn", "ForceOff", "GracefulShutdown", "PowerCycle", "GracefulRestart", "ForceRestart"}:
        raise ValueError("unknown Redfish power action")
    receipt_owner = name
    if role == "host-os" and config.get("user.dsx.tenant-instance"):
        iid = str(UUID(config["user.dsx.tenant-instance"]))
        name = chassis + "-tenant-" + iid
        if data["status"] != "Stopped":
            raise ValueError("both boot environments claim the host-facing NIC")
        data = json.loads(command("incus", "query", "/1.0/instances/" + name))
        tenant = data["config"]
        selection = json.loads(tenant["user.dsx.boot-selection"])
        if (data["type"] != "container" or tenant.get("user.dsx.fleet") != fleet
                or tenant.get("user.dsx.role") != "tenant-os" or tenant.get("user.dsx.chassis") != chassis
                or selection["instance"] != iid or selection["fingerprint"] != tenant.get("volatile.base_image")):
            raise ValueError("tenant power binding changed")
    state = data["status"]
    if state not in {"Stopped", "Running"}:
        raise ValueError("power target is busy: " + name)
    if action in {"ForceOff", "GracefulShutdown"}:
        if state == "Running":
            command("incus", "stop", name, *(["--force"] if action == "ForceOff" else ["--timeout", "25"]))
    elif state == "Stopped":
        command("incus", "start", name)
    elif record["last_down"] > previous:
        # Re-reading after an interrupted acknowledgement must not reboot the OS twice.
        runtime = json.loads(command("incus", "query", "/1.0/instances/" + name + "/state"))
        pid = int(runtime["pid"])
        ticks = int(Path(f"/proc/{pid}/stat").read_text().rsplit(")", 1)[1].split()[19])
        boot = time.time_ns() - int(time.clock_gettime(time.CLOCK_BOOTTIME) * 1e9)
        started = boot + ticks * 1_000_000_000 // os.sysconf("SC_CLK_TCK")
        if started < record["last_down"]:
            command("incus", "restart", name, *(["--force"] if action != "GracefulRestart" else ["--timeout", "25"]))
    command("incus", "config", "set", receipt_owner, marker + "=" + str(at))


def apply_serialized(fleet, target, record):
    if target[2] != "host-os":
        return apply(fleet, target, record)
    # Serialize Redfish power events with the host-userspace handoff.
    with (Path("/run/lock") / ("devlab-" + target[3] + "-userspace.lock")).open("a") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX)
        return apply(fleet, target, record)


def observe_rail(fleet, chassis, worker, primary=None):
    # Only a transition published by the Rust host BMC can energize the
    # paired DPU. Read the non-secret event through Incus, outside Redfish.
    bmc = chassis + "-host-bmc"
    for name, role in ((bmc, "host-bmc"), (worker, "dpu-os")):
        node = json.loads(command("incus", "query", "/1.0/instances/" + name))
        cfg = node["config"]
        if (node["name"] != name or node["type"] != "container" or cfg.get("user.dsx.fleet") != fleet
                or cfg.get("user.dsx.chassis") != chassis or cfg.get("user.dsx.role") != role
                or cfg.get("user.dsx.workshop") != fleet or cfg.get("user.dsx.worker") != ((primary or worker) if role == "host-bmc" else worker)):
            raise ValueError("chassis power binding changed: " + name)
        if role == "host-bmc" and node["status"] != "Running":
            return
    raw = command("incus", "exec", bmc, "--", "sh", "-ec",
                  'p=/run/devlab-power/state.json; if test -f "$p"; then cat "$p"; fi')
    if not raw:
        return {}
    event = json.loads(raw)
    stamp = event["at"]
    if type(stamp) is not int or stamp <= 0:
        raise ValueError("invalid Rust BMC transition")
    if event["state"] != "On":
        return event
    marker = "user.dsx.rust-power-on"
    if stamp <= int(cfg.get(marker, "0")):
        return event
    if node["status"] == "Stopped":
        command("incus", "start", worker)
    elif node["status"] != "Running":
        return
    command("incus", "config", "set", worker, marker + "=" + str(stamp))
    return event


def reconcile(config):
    os.environ["INCUS_PROJECT"] = config.get("project", "default")
    for chassis, workers in config.get("rails", {}).items():
        if isinstance(workers, str):
            workers = [workers]
        events = [observe_rail(config["fleet"], chassis, w, workers[0]) for w in workers]
        event = events[0]
        bmc = chassis + "-host-bmc"
        if event is None:
            continue
        record = {"at": event["at"], "last_down": event["at"],
                  "action": {"On": "On", "Off": "ForceOff"}[event["state"]]} if event else None
        raw = command("incus", "exec", bmc, "--", "sh", "-ec",
                      'p=/run/devlab-power/restart.json; if test -f "$p"; then cat "$p"; fi')
        if raw:
            restart = json.loads(raw)
            if restart["action"] not in ("GracefulRestart", "ForceRestart"):
                raise ValueError("invalid Rust BMC restart observation")
            if record is None or restart["at"] > record["at"]:
                record = restart
        if record is None:
            continue
        with (Path("/run/lock") / ("devlab-" + chassis + "-userspace.lock")).open("a") as lock:
            fcntl.flock(lock, fcntl.LOCK_EX)
            apply_power(config["fleet"], chassis + "-host-os", "host-os", chassis, record,
                        tenant_only=record["action"] in ("On", "ForceOff"))
    if config.get("rails") and not config["targets"]:
        return
    config_path = config.get("management_kubeconfig")
    k = ["microk8s", "kubectl"]
    if config_path:
        folder = Path("/var/lib/dsx-devlab-management") / str(UUID(Path(config_path).parent.name))
        if config_path != str(folder / "kubeconfig"):
            raise ValueError("invalid management kubeconfig path")
        k = [str(folder / "bin/kubectl"), "--kubeconfig", config_path]
    k.extend(["-n", config["namespace"]])
    fleet = config["fleet"]
    os.environ["INCUS_PROJECT"] = config.get("project", "default")
    pods = json.loads(command(*k, "get", "pods", "-l", "dante.nvidia.com/simulator-fleet="+fleet, "-o", "json"))
    pod, = [p["metadata"]["name"] for p in pods["items"] if not p["metadata"].get("deletionTimestamp")
            and any(c["name"] == "devlab" for c in p["spec"]["containers"])]
    # Only narrow reset receipts leave the Pod. The other files contain credentials.
    read = """import json,pathlib
root=pathlib.Path('/dpu-certificates')
print(json.dumps({p.stem.removeprefix('chassis-power-'):json.loads(p.read_bytes())
                  for p in root.glob('chassis-power-*.json')}))"""
    records = json.loads(command(*k, "exec", pod, "-c", "devlab", "--", "python3", "-c", read))
    with concurrent.futures.ThreadPoolExecutor(max_workers=4) as pool:
        jobs = [pool.submit(apply_serialized, fleet, target, records[ip]) for ip, target in config["targets"].items() if ip in records]
        for job in jobs:
            job.result()


if __name__ == "__main__":
    reconcile(json.loads(Path(sys.argv[1]).read_text()))
