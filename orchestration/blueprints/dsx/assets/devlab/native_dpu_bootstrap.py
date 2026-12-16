# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Release the stock DPF provisioning service with its own BFB configuration."""
from contextlib import nullcontext
from datetime import datetime
import json
from pathlib import PurePosixPath
import re
import time
from uuid import UUID

import yaml

from prepare_simulated_nodes import bfb_registry, call, get

AGENT_CONF = "/opt/dpf/dpuagent.conf"
BOOTSTRAP = "/var/lib/dpf/dpuagent/bootstrap-kubeconfig"
FLAVOR = "/opt/dpf/dpuflavor.yaml"


def bfb_transferred(status, cfg):
    # DPF v26.4.0 can publish True/FailToInstall when the Redfish request
    # succeeded at the HTTP layer but the installation task ended in Exception.
    return (status.get("phase") != "Error" and status.get("bfCFGFile") == cfg and
            any(c.get("type") == "BFBTransferred" and c.get("status") == "True" and
                c.get("reason") == "BFBTransferred" for c in status.get("conditions", [])))


def cloud_file(bfcfg, target):
    # DPF writes a literal cloud-init here-document in bf.cfg. Never execute
    # the installer shell script when translating a BFB boot to a system container.
    header = r"cat << \EOF > /mnt" + target
    _, sep, content = bfcfg.partition(header + "\n")
    cloud, end, after = content.partition("\nEOF\n")
    if not sep or not end or header in after:
        raise ValueError("expected one DPF cloud-init file: " + target)
    return cloud + "\n"


def cloud_user_data(bfcfg):
    cloud = cloud_file(bfcfg, "/var/lib/cloud/seed/nocloud-net/user-data")
    if not cloud.startswith("#cloud-config\n"):
        raise ValueError("expected DPF cloud-config")
    return cloud


def agent_files(cloud, namespace, name, uid, flavor):
    paths = {AGENT_CONF, BOOTSTRAP, FLAVOR}
    result = {}
    cloud_files = yaml.safe_load(cloud)["write_files"]
    for item in cloud_files:
        path = item["path"]
        if path in paths:
            if path in result or item.get("append") or not isinstance(item["content"], str):
                raise ValueError("unexpected DPF bootstrap file")
            result[path] = item["content"]
    if result.keys() != paths:
        raise ValueError("incomplete DPF bootstrap files")
    args = result[AGENT_CONF].splitlines()
    for key, value in {"dpu-name": name, "dpu-namespace": namespace, "dpu-uid": uid,
                       "bootstrap-kubeconfig": BOOTSTRAP, "dpuflavor": FLAVOR, "zero-trust-mode": "true"}.items():
        if [line for line in args if line.startswith("--"+key+"=")] != ["--"+key+"="+value]:
            raise ValueError("DPF agent configuration conflicts with bound device")
    supplied = yaml.safe_load(result[FLAVOR])
    # DPF's typed Go serializer omits an explicitly empty raw payload.
    for spec in (supplied["spec"], flavor["spec"]):
        # DPF serializes an empty GRUB parameter list with omitempty.
        grub = spec.get("grub", {})
        if grub.get("kernelParameters") == []:
            del grub["kernelParameters"]
        for entry in spec.get("configFiles", []):
            entry.setdefault("raw", "")
    if (supplied["metadata"]["uid"] != flavor["metadata"]["uid"] or supplied["spec"] != flavor["spec"]):
        raise ValueError("DPF bootstrap flavor differs from the bound DPUFlavor")
    modes = {path: "0600" for path in paths}
    for entry in supplied["spec"].get("configFiles", []):
        path = entry["path"]
        target = PurePosixPath(path)
        if (not target.is_absolute() or path != str(target) or ".." in target.parts or path in modes
                or entry["operation"] != "override" or not re.fullmatch(r"0[0-7]{3}", entry["permissions"])):
            raise ValueError("invalid DPF static file declaration")
        # The enclosing cloud-init template may normalize the trailing newline.
        item, = [f for f in cloud_files if f["path"] == path]
        if item.get("append") or item["content"].rstrip("\n") != entry["raw"].rstrip("\n"):
            raise ValueError("DPF static file differs from the bound flavor")
        result[path] = item["content"]
        modes[path] = entry["permissions"]
    return {path.lstrip("/"): data for path, data in result.items()}, modes


def start(dpf, namespace, name, serial, inside, archive, *, preparation=None, reserve_node=None):
    uid = None
    deadline = time.monotonic() + 900
    while True:
        dpu = get(dpf, "dpu", name)
        if dpu:
            current = str(UUID(dpu["metadata"]["uid"]))
            if (uid not in (None, current) or dpu["metadata"].get("deletionTimestamp")
                    or dpu["spec"]["serialNumber"] != serial or dpu.get("status", {}).get("phase") == "Error"):
                raise ValueError("DPF device changed or failed during bootstrap: " + name)
            uid = current
            cfg = "/bfb/bfcfg/" + namespace + "_" + name + "_" + uid
            status = dpu.get("status", {})
            if bfb_transferred(status, cfg):
                break
        elif uid:
            raise ValueError("DPF device disappeared during bootstrap: " + name)
        if time.monotonic() >= deadline:
            raise TimeoutError("DPF did not transfer this device's BFB: " + name)
        time.sleep(5)

    with preparation or nullcontext():
        runtime_input = install(dpf, namespace, name, uid, dpu, cfg, inside, archive)
    if reserve_node is not None:
        # At BFB transfer DPF has retired the previous device. Reserve the
        # tenant Node before starting kubeadm with the replacement identity.
        reserve_node(dpu)
    if runtime_input is not None:
        # A slow apt transaction on one worker must not hold up another
        # worker's handoff while DPF's installation deadlines are running.
        result = inside("flock", "-w", "60", "/run/devlab-dpf-bootstrap.lock",
                        "/usr/local/lib/devlab/bootstrap-cloud-init.py", data=runtime_input)
        print(name + ": " + result.decode().strip(), flush=True)
    # NICo powers the worker off during the BFB installation. Its Kubernetes
    # bootstrap token and kubelet must be started on the resulting boot.
    wait_for_install_reboot(dpf, name, uid, inside)
    return uid


def install(dpf, namespace, name, uid, dpu, cfg, inside, archive):
    def registry_file(path):
        return call(dpf, "exec", "bfb-registry", "--", "sh", "-ec",
                    'while IFS= read -r line || [ -n "$line" ]; do printf "%s\\n" "$line"; done < "$1"',
                    "read", path)
    packages = registry_file("/deb/Packages")
    package, = [s for s in packages.split("\n\n") if "Package: dpu-agent" in s.splitlines()
                and "Architecture: arm64" in s.splitlines()]
    fields = dict(line.split(": ", 1) for line in package.splitlines() if re.match(r"^[A-Za-z0-9-]+: ", line))
    digest = fields["SHA256"]
    if not re.fullmatch(r"[0-9a-f]{64}", digest):
        raise ValueError("invalid DPF package digest")
    runtime = inside("sh", "-c", "if test -x /usr/local/lib/devlab/bootstrap-cloud-init.py; then echo yes; fi").strip()
    if not runtime and inside("cat", "/usr/share/devlab/dpu-agent.sha256").decode().strip() != digest:
        raise ValueError("DPU image and deployed DPF agent package differ")
    flavor = get(dpf, "dpuflavor", dpu["spec"]["dpuFlavor"])
    bfcfg = registry_file(cfg)
    cloud = cloud_user_data(bfcfg)
    files, modes = agent_files(cloud, namespace, name, uid, flavor)
    if runtime:
        network = cloud_file(bfcfg, "/etc/cloud/cloud.cfg.d/dpf.cfg")
        if yaml.safe_load(network) != {"network": {"config": "disabled"}}:
            raise ValueError("unexpected DPF cloud-init network policy")
        sources = [item["content"].split() for item in yaml.safe_load(cloud)["write_files"]
                   if item["path"] == "/etc/apt/sources.list.d/dpf.list"]
        if sources != [["deb", "[trusted=yes]", "http://" + bfb_registry(dpf) + "/deb", "./"]]:
            raise ValueError("DPF agent source does not match the selected BFB registry")
    current = get(dpf, "dpu", name)
    if (not current or current["metadata"]["uid"] != uid or current["metadata"].get("deletionTimestamp")
            or current["spec"]["serialNumber"] != dpu["spec"]["serialNumber"]
            or current["spec"]["dpuFlavor"] != flavor["metadata"]["name"]
            or not bfb_transferred(current.get("status", {}), cfg)):
        raise ValueError("DPF device or BFB installation changed during bootstrap")
    if runtime:
        modes[FLAVOR] = "0400"
        return json.dumps({"uid": uid, "cloud": cloud, "network": network,
                           "version": fields["Version"], "digest": digest,
                           "modes": modes}).encode()
    inside("flock", "-w", "60", "/run/devlab-dpf-bootstrap.lock", "python3", "-c", INSTALL,
           uid, json.dumps(modes), data=archive(files))


def confirmed_external_reboot(dpf, device, conflict, inside):
    # On a paired tray the DPUNode controller can overwrite one successful
    # reboot condition when its update of the other DPU conflicts.
    status = device["status"]
    if (conflict.get("reason") != "FailedToProcessExternalReboot"
            or "the object has been modified" not in conflict.get("message", "")
            or status.get("phase") not in ("DPU Cluster Config", "Node Effect Removal", "Ready")):
        return False
    spec = device["spec"]
    node = get(dpf, "dpunode", spec["dpuNodeName"])
    if (not node or node["metadata"].get("deletionTimestamp")
            or node["spec"].get("nodeRebootMethod", {}).get("external") is None
            or "provisioning.dpu.nvidia.com/dpunode-external-reboot-required" in node["metadata"].get("annotations", {})
            or not any(d.get("name") == spec["dpuDeviceName"] for d in node["spec"].get("dpus", []))):
        return False
    def transition(conditions, kind, value):
        return next((c.get("lastTransitionTime") for c in conditions
                     if c["type"] == kind and c["status"] == value), None)

    agent = status.get("agentStatus") or {}
    installed = transition(status["conditions"], "OSInstalled", "True")
    handled = transition(agent.get("conditions", []), "RebootHandled", "True")
    completed = transition(node["status"].get("conditions", []), "DPUNodeRebootInProgress", "False")
    times = [node["metadata"].get("creationTimestamp"), installed, agent.get("lastStartupTime"), handled, completed]
    if not all(times):
        return False
    created_at, installed_at, started_at, handled_at, completed_at = (
        datetime.fromisoformat(t.replace("Z", "+00:00")).timestamp() for t in times)
    # An agent restart alone does not prove the worker restarted. Read PID 1's
    # userspace start time from the serial- and fleet-checked DPU instance.
    boot = inside("systemctl", "--timestamp=unix", "show", "-p", "UserspaceTimestamp", "--value").decode().strip()
    return (re.fullmatch(r"@[0-9]+", boot) is not None
            and created_at <= installed_at < int(boot[1:]) <= min(started_at, handled_at, completed_at))


def wait_for_install_reboot(dpf, name, uid, inside=None):
    deadline = time.monotonic() + 900
    while True:
        device = get(dpf, "dpu", name)
        if (not device or device["metadata"]["uid"] != uid or device["metadata"].get("deletionTimestamp")
                or device.get("status", {}).get("phase") in ("Error", "Deleting")):
            raise ValueError("DPF device changed or failed during installation reboot: " + name)
        # DPF can enter configuration before it requests the power cycle.
        # Wait for its reboot receipt before handing the worker to kubelet.
        condition = next((c for c in device["status"].get("conditions", []) if c["type"] == "Rebooted"), {})
        if condition.get("status") == "True":
            return
        if inside and condition.get("status") == "False" and confirmed_external_reboot(dpf, device, condition, inside):
            current = get(dpf, "dpu", name)
            if (not current or current["metadata"]["uid"] != uid or current["metadata"].get("deletionTimestamp")
                    or current["status"].get("phase") not in ("DPU Cluster Config", "Node Effect Removal", "Ready")
                    or current["status"].get("bfCFGFile") != device["status"].get("bfCFGFile")):
                raise ValueError("DPF installation changed while confirming the external reboot: " + name)
            print(f"{name}: verified external reboot after DPF status update conflict (DPU UID {uid})", flush=True)
            return
        if time.monotonic() >= deadline:
            raise TimeoutError("DPF did not complete the installation reboot: " + name)
        time.sleep(5)


# Executed in the selected DPU OS filesystem. Only publish the launch
# configuration after its dependencies are complete; repeated joins preserve
# the active service and the stock agent's issued credentials.
INSTALL = r"""
import json, os, shutil, stat, subprocess, sys, tarfile, tempfile
from pathlib import Path
uid, modes = sys.argv[1], json.loads(sys.argv[2])
conf = Path("/opt/dpf/dpuagent.conf")
state = Path("/var/lib/dpf/dpuagent")
state.mkdir(mode=0o700, parents=True, exist_ok=True)
changes = {}
seen = set()
with tarfile.open(fileobj=sys.stdin.buffer, mode="r|") as stream:
    for member in stream:
        path = Path("/" + member.name)
        if not member.isfile() or str(path) not in modes or path in seen or path.resolve() != path:
            raise ValueError("invalid DPF file destination")
        seen.add(path)
        data = stream.extractfile(member).read()
        mode = int(modes[str(path)], 8)
        if path == conf:
            launch = data, mode
        if not path.exists() or path.read_bytes() != data or stat.S_IMODE(path.stat().st_mode) != mode:
            changes[path] = data, mode
if seen != {Path(p) for p in modes} or conf not in seen:
    raise ValueError("incomplete DPF bootstrap archive")
def unit(*args):
    subprocess.run(["systemctl", *args, "dpu-agent.service"], check=True)
if changes:
    unit("stop")
    old = conf.read_text().splitlines() if conf.exists() else []
    conf.unlink(missing_ok=True)
    changes[conf] = launch
    if "--dpu-uid=" + uid not in old:
        (state / "kubeconfig").unlink(missing_ok=True)
        if (state / "pki").exists():
            shutil.rmtree(state / "pki")
    for path in sorted(changes, key=lambda p: p == conf):
        data, mode = changes[path]
        path.parent.mkdir(parents=True, exist_ok=True)
        with tempfile.NamedTemporaryFile(dir=path.parent, delete=False) as out:
            out.write(data)
            os.fchmod(out.fileno(), mode)
        os.replace(out.name, path)
unit("enable", "--now")
"""
