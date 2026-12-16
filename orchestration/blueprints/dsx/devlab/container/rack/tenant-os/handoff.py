#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Select one of a chassis's two userspaces. Run on the Incus host."""
import argparse
import fcntl
import json
from pathlib import Path
import re
import subprocess
import sys
import time
from uuid import UUID


def require(condition, message):
    if not condition:
        raise ValueError(message)


def run(*args):
    return subprocess.check_output(args, text=True, timeout=120).strip()


def apply(project, chassis, action, selection, receipt, observed):
    iid = str(UUID(selection["instance"]))
    require(re.fullmatch(r"[a-z0-9-]{1,40}", chassis), "invalid chassis")
    # Only consume the OS that NICo selected for this allocated hardware.
    host, instance, os = (observed[k] for k in ("machine", "instance", "os"))
    require(host["id"] == instance["machineId"] == selection["machine"]
            and host["instanceId"] == instance["id"] == iid
            and instance["operatingSystemId"] == os["id"] == selection["os"]
            and os["isActive"]
            and host["status"] == "InUse" and instance["status"] == "Ready",
            "NICo boot assignment changed")
    artifacts = selection["artifacts"]
    if os.get("ipxeScript"):
        # Compare a static supported selection. Never run received iPXE text.
        expected = ["#!ipxe", "kernel " + artifacts["kernel"] + " " + selection["kernelParams"],
                    "initrd " + artifacts["initrd"], "boot"]
        require(os["ipxeScript"].strip().splitlines() == expected
                and instance.get("ipxeScript") in (None, "", os["ipxeScript"]), "iPXE selection changed")
    else:
        require(not instance.get("ipxeScript")
                and {v["name"]: v["url"] for v in os["ipxeTemplateArtifacts"]} == artifacts,
                "NICo boot artifacts changed")
    port, = instance["interfaces"]
    mac = port["macAddress"].lower()
    require(port["status"] == "Ready" and mac == selection["mac"], "allocation interface changed")
    image = receipt["fingerprint"]
    require(receipt["role"] == "tenant-os" and receipt["architecture"] == "aarch64"
            and receipt["rootfsSHA256"] == selection["rootfsSHA256"]
            and image == selection["fingerprint"], "tenant rootfs binding changed")

    def incus(*args):
        return run("incus", "--project", project, *args)

    def node(name):
        return next((n for n in json.loads(incus("list", name, "--format=json"))
                     if n["name"] == name), None)

    scout = chassis + "-host-os"
    tenant = chassis + "-tenant-" + iid
    original = node(scout)
    require(original and original["type"] == "container"
            and original["config"].get("user.dsx.role") == "host-os"
            and original["config"].get("user.dsx.chassis") == chassis
            and original["devices"]["tenant"]["hwaddr"].lower() == mac, "Scout identity changed")
    fleet = original["config"]["user.dsx.fleet"]
    bridge = selection["bridge"]
    require(re.fullmatch(r"br-[0-9a-f]{12}", bridge)
            and Path("/sys/class/net", bridge, "bridge").is_dir(), "missing tenant access bridge")
    net, = json.loads(run("docker", "network", "inspect", selection["accessNetwork"]))
    labels = net["Labels"] or {}
    require(re.fullmatch(r"nvl72-r01-host-(0[1-9]|1[0-8])", chassis), "unexpected NVL72 compute tray")
    candidate = re.fullmatch(r"([a-z0-9][a-z0-9-]{0,41}-hbn)_host_pf", net["Name"])
    require(candidate is not None, "unexpected NVL72 host PF network")
    compose_project = candidate[1]
    worker = node(original["config"]["user.dsx.worker"])
    require(worker and worker["config"].get("user.dsx.chassis") == chassis
            and worker["config"].get("user.dsx.role") == "dpu-os"
            and worker["config"].get("user.dsx.fleet") == fleet, "primary DPU identity changed")
    uplink, = json.loads(run("docker", "network", "inspect", compose_project + "_p0"))
    require(worker["devices"].get("devlab-hbn-p0", {}).get("parent") == "br-" + uplink["Id"][:12],
            "HBN uplink is bound to a different DPU")
    compose_pf = (net["Name"] == compose_project + "_host_pf"
                  and labels.get("com.docker.compose.project") == compose_project
                  and labels.get("com.docker.compose.network") == "host_pf")
    require(net["Internal"] and net["Driver"] == "bridge" and compose_pf
            and bridge == "br-" + net["Id"][:12], "tenant access network changed")
    binding = json.dumps(selection, sort_keys=True, separators=(",", ":"))
    lock = Path("/run/lock", "devlab-" + chassis + "-userspace.lock")
    with lock.open("a") as handle:
        fcntl.flock(handle, fcntl.LOCK_EX)
        require(0 <= time.time() - observed["observedAt"] < 60, "refresh NICo assignment before handoff")
        original = node(scout)
        active_key = "user.dsx.tenant-instance"
        require(original["config"].get(active_key, iid) == iid, "different tenant owns this chassis")
        n = node(tenant)
        if n is None:
            require(action == "stage", "stage the selected tenant image first")
            incus("init", image, tenant, "--no-profiles", "--storage", original["devices"]["root"]["pool"],
                  "-c", "user.dsx.role=tenant-os", "-c", "user.dsx.chassis=" + chassis,
                  "-c", "user.dsx.fleet=" + fleet, "-c", "user.dsx.boot-selection=" + binding,
                  "-c", "boot.autostart=false", "-c", "security.guestapi=false",
                  "-c", "limits.memory=" + original["config"]["limits.memory"])
            n = node(tenant)
        require(n["type"] == "container" and n["config"].get("volatile.base_image") == image
                and n["config"].get("user.dsx.boot-selection") == binding
                and n["config"].get("user.dsx.chassis") == chassis
                and n["config"].get("user.dsx.role") == "tenant-os"
                and n["config"].get("user.dsx.fleet") == fleet
                and not n["profiles"], "tenant image or persisted selection changed")
        nic = dict(type="nic", name="tenant0", nictype="bridged", parent=bridge, hwaddr=mac)
        if action == "stage" and "tenant" not in n["devices"]:
            incus("config", "device", "add", tenant, "tenant", "nic",
                  *[k + "=" + v for k, v in nic.items() if k != "type"])
            n = node(tenant)
        require(set(n["expanded_devices"]) == {"root", "tenant"} and n["devices"]["tenant"] == nic,
                "unexpected tenant devices")
        if action == "stage":
            return tenant
        require(original["status"] in ("Stopped", "Running") and n["status"] in ("Stopped", "Running"),
                "one of the images is busy")
        if action == "scout":
            if n["status"] == "Running":
                incus("stop", tenant, "--timeout", "30")
            if n["config"].get("boot.autostart") != "false":
                incus("config", "set", tenant, "boot.autostart=false")
            if active_key in original["config"]:
                incus("config", "unset", scout, active_key)
            if original["status"] == "Stopped":
                incus("start", scout)
            return scout
        if active_key not in original["config"]:
            # A power observation from before allocation belongs to Scout.
            incus("config", "set", scout, active_key + "=" + iid,
                  "user.dsx.power-receipt=" + str(time.time_ns()))
        try:
            if original["status"] == "Running":
                incus("stop", scout, "--timeout", "30")
            if n["status"] == "Stopped":
                incus("start", tenant)
            # Incus restores previously running instances after a Spark reboot.
            if "boot.autostart" in n["config"]:
                incus("config", "unset", tenant, "boot.autostart")
        except subprocess.SubprocessError:
            if node(tenant)["status"] == "Stopped":
                incus("config", "unset", scout, active_key)
                if original["status"] == "Running" and node(scout)["status"] == "Stopped":
                    incus("start", scout)
            raise
        return tenant


if __name__ == "__main__":
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("action", choices=("stage", "tenant", "scout"))
    cli.add_argument("project")
    cli.add_argument("chassis")
    for name in ("selection", "receipt"):
        cli.add_argument(name, type=Path)
    cli.add_argument("observed", help="fresh NICo readback file, or - for standard input")
    args = cli.parse_args()
    observed = json.load(sys.stdin) if args.observed == "-" else json.loads(Path(args.observed).read_bytes())
    print(apply(args.project, args.chassis, args.action,
                json.loads(args.selection.read_bytes()), json.loads(args.receipt.read_bytes()), observed))
