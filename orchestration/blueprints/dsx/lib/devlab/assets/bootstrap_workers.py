# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Run the packaged tenant join on the selected Incus host before Scout polls NICo."""
import base64
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
from uuid import UUID
import time


SCRIPTS = {"bootstrap_workers.py", "prepare_simulated_nodes.py", "join_guestless_workers.py",
           "guestless_worker_host.py", "native_dpu_bootstrap.py"}


def select_management_tools(kubeconfig):
    root = Path("/var/lib/dsx-devlab-management")
    config = Path(kubeconfig)
    if root not in config.parents:
        return
    folder = root / str(UUID(config.parent.name))
    if config != folder / "kubeconfig":
        raise ValueError("invalid management kubeconfig path")
    # The child join scripts also run kubectl against a temporary tenant config.
    os.environ["PATH"] = os.pathsep.join((str(folder / "bin"), os.environ["PATH"]))


def bootstrap(fleet, plan, stage):
    sys.path.insert(0, str(stage))
    from prepare_simulated_nodes import get
    kubeconfig = plan["kubeconfig"]
    select_management_tools(kubeconfig)
    tenant = plan["tenant"]
    namespace, cluster = tenant["namespace"], tenant["cluster"]
    dpf = ["kubectl", "--kubeconfig", kubeconfig, "--request-timeout=15s", "-n", namespace]
    expected = set(plan["workers"])
    nodes = json.loads(subprocess.check_output(["incus", "list", "user.dsx.fleet=" + fleet,
                                                "user.dsx.role=dpu-os", "--format=json"]))
    if ({n["name"] for n in nodes} != expected or not nodes or any(
            n["type"] != "container" or n["config"]["volatile.base_image"] != plan["image"]
            for n in nodes)):
        raise ValueError("native worker inventory differs from the selected role image or fleet")
    deadline = time.monotonic() + 900
    while True:
        devices = {d["metadata"]["name"]: d for d in get(dpf, "dpus")}
        if all(name in devices and not devices[name]["metadata"].get("deletionTimestamp") for name in expected):
            break
        if time.monotonic() >= deadline:
            raise TimeoutError("DPF did not create the selected compute tray devices")
        time.sleep(5)
    common, join = commands(fleet, plan, stage)
    subprocess.run([sys.executable, stage / "prepare_simulated_nodes.py", *common, "--kubelet-managed"], check=True)
    subprocess.run(join, check=True)
    return {n["name"]: n["config"]["volatile.uuid"] for n in nodes}


def commands(fleet, plan, stage):
    common = ["--kubeconfig", plan["kubeconfig"], "--core-namespace", plan["core"],
              "--dpf-namespace", plan["tenant"]["namespace"], "--cluster", plan["tenant"]["cluster"], "--fleet", fleet]
    join = [sys.executable, "-B", stage / "join_guestless_workers.py", *common,
            "--worker-image", plan["image"], "--local-incus", "--incus-project", os.environ["INCUS_PROJECT"],
            "--preserve-conntrack-size"]
    if plan["registry"]["registry"]:
        join += ["--http-registry", plan["registry"]["registry"], "--http-registry-endpoint", plan["registry"]["endpoint"]]
    return common, join


def write(path, data):
    with tempfile.NamedTemporaryFile(dir=path.parent, delete=False) as f:
        f.write(data.encode())
    os.replace(f.name, path)


def generation(device, namespace, name):
    from native_dpu_bootstrap import bfb_transferred
    if not device or device["metadata"].get("deletionTimestamp"):
        return None
    uid = str(UUID(device["metadata"]["uid"]))
    cfg = f"/bfb/bfcfg/{namespace}_{name}_{uid}"
    return uid if bfb_transferred(device.get("status", {}), cfg) else None


def bound_uid(name):
    config = subprocess.check_output(["incus", "exec", name, "--", "cat", "/opt/dpf/dpuagent.conf"], text=True)
    uid, = [line.removeprefix("--dpu-uid=") for line in config.splitlines() if line.startswith("--dpu-uid=")]
    return str(UUID(uid))


def install_watch(fleet, plan, files, instances):
    root = Path("/var/lib/dsx/bfb-bootstrap") / fleet
    root.mkdir(parents=True, exist_ok=True, mode=0o700)
    if (root.is_symlink() or root.stat().st_uid != 0 or root.stat().st_mode & 0o077
            or set(files) != SCRIPTS):
        raise ValueError("unexpected Devlab BFB bootstrap directory or package")
    unit = "dsx-bfb-bootstrap-" + fleet
    marker = "# Devlab BFB bootstrap: " + fleet + "\n"
    units = Path("/etc/systemd/system")
    svc = units / (unit + ".service")
    timer = units / (unit + ".timer")
    for path in (svc, timer):
        if path.is_symlink() or (path.exists() and not path.read_text().startswith(marker)):
            raise ValueError("foreign BFB bootstrap unit: " + str(path))
    if timer.exists():
        subprocess.run(["systemctl", "stop", timer.name, svc.name], check=True)
    for filename, data in files.items():
        write(root / filename, data)
    config = {"fleet": fleet, "plan": plan, "project": os.environ["INCUS_PROJECT"], "instances": instances}
    write(root / "config.json", json.dumps(config))
    # Bind the initial receipt to the UID actually installed by the foreground join.
    write(root / "completed.json", json.dumps({name: bound_uid(name) for name in instances}))
    write(svc, marker + "[Unit]\nDescription=Apply completed DPF BFB installations to Devlab workers\n"
          + "[Service]\nType=oneshot\nEnvironment=PYTHONDONTWRITEBYTECODE=1\n"
          + f"ExecStart=/usr/bin/python3 -B {root}/bootstrap_workers.py --reconcile\n")
    write(timer, marker + "[Unit]\nDescription=Watch DPF BFB installation receipts\n"
          + "[Timer]\nOnBootSec=30s\nOnUnitInactiveSec=30s\n[Install]\nWantedBy=timers.target\n")
    subprocess.run(["systemctl", "daemon-reload"], check=True)
    subprocess.run(["systemctl", "enable", "--now", timer.name], check=True)


def reconcile(root):
    from prepare_simulated_nodes import get
    config = json.loads((root / "config.json").read_bytes())
    plan, fleet = config["plan"], config["fleet"]
    select_management_tools(plan["kubeconfig"])
    os.environ["INCUS_PROJECT"] = config["project"]
    namespace = plan["tenant"]["namespace"]
    kube = ["kubectl", "--kubeconfig", plan["kubeconfig"], "--request-timeout=15s", "-n", namespace]
    devices = {d["metadata"]["name"]: d for d in get(kube, "dpus")}
    nodes = json.loads(subprocess.check_output(["incus", "list", "user.dsx.fleet=" + fleet,
                                               "user.dsx.role=dpu-os", "--format=json"]))
    completed_path = root / "completed.json"
    completed = json.loads(completed_path.read_bytes())
    _, join = commands(fleet, plan, root)
    errors = []
    pending = {}
    for node in nodes:
        name, cfg = node["name"], node["config"]
        if name not in config["instances"] or node["status"] != "Running":
            continue
        uid = generation(devices.get(name), namespace, name)
        if not uid or completed.get(name) == uid:
            continue
        try:
            if (node["type"] != "container" or cfg["volatile.base_image"] != plan["image"]
                    or cfg["volatile.uuid"] != config["instances"][name]):
                raise ValueError("Incus instance or image changed")
            # DPF can request shutdown immediately after the new provisioning
            # agent starts. Wait for NICo's BMC cycle before restarting kubelet.
            if devices[name]["status"].get("phase") == "Rebooting" and bound_uid(name) == uid:
                continue
            pending[name] = uid
        except (ValueError, subprocess.SubprocessError) as error:
            errors.append(f"{name}: {error}")
    if pending:
        # Paired DPUs share a host power cycle. The joiner's existing pool
        # delivers all seeds before waiting for the host's reboot.
        selection = [arg for name in pending for arg in ("--node", name)]
        try:
            subprocess.run([*join, *selection], check=True)
        except subprocess.CalledProcessError as error:
            raise RuntimeError("BFB bootstrap pending for " + ", ".join(pending)) from error
        for name, uid in pending.items():
            if bound_uid(name) != uid or generation(get(kube, "dpu", name), namespace, name) != uid:
                errors.append(f"{name}: DPU changed during BFB bootstrap")
            else:
                completed[name] = uid
        write(completed_path, json.dumps(completed))
    if errors:
        raise RuntimeError("BFB bootstrap pending for " + ", ".join(errors))


if __name__ == "__main__":
    if sys.argv[1:] == ["--reconcile"]:
        reconcile(Path(__file__).resolve().parent)
    else:
        fleet, encoded = sys.argv[1:]
        cfg = json.loads(base64.b64decode(encoded))
        files = cfg.pop("files")
        if set(files) != SCRIPTS:
            raise ValueError("incomplete Devlab worker bootstrap package")
        with tempfile.TemporaryDirectory(prefix="devlab-dpf-") as tmp:
            stage = Path(tmp)
            for name, contents in files.items():
                (stage / name).write_text(contents)
            instances = bootstrap(fleet, cfg, stage)
            install_watch(fleet, cfg, files, instances)
