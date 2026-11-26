# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Reconcile Calico on the dedicated single-node MicroK8s NICo host."""

import copy
import hashlib
import ipaddress
import json
import os
from pathlib import Path
import re
import stat
import subprocess
import sys
import tempfile
import time

METHOD = "kubernetes-internal-ip"
DESIRED = {"IP": "autodetect", "IP_AUTODETECTION_METHOD": METHOD}
MANIFEST = Path("/var/snap/microk8s/current/args/cni-network/cni.yaml")


def manifest_documents(output):
    # kubectl can print a JSON object per input YAML document, not one List.
    decoder = json.JSONDecoder()
    resources = []
    remaining = output.strip()
    while remaining:
        document, end = decoder.raw_decode(remaining)
        resources.extend(document["items"] if document.get("kind") == "List" else [document])
        remaining = remaining[end:].strip()
    if not resources:
        raise RuntimeError("saved CNI manifest contains no resources")
    return {"apiVersion": "v1", "kind": "List", "items": resources}


def node_identity(nodes):
    if len(nodes["items"]) != 1:
        raise RuntimeError("NICo MicroK8s setup requires a dedicated single-node cluster")
    node = nodes["items"][0]
    addresses = [ipaddress.ip_address(a["address"]) for a in node["status"]["addresses"]
                 if a["type"] == "InternalIP"]
    ipv4 = [a for a in addresses if a.version == 4]
    if len(ipv4) != 1 or ipv4[0].is_loopback or ipv4[0].is_link_local or ipv4[0].is_unspecified or ipv4[0].is_multicast:
        raise RuntimeError("expected one usable Kubernetes IPv4 InternalIP")
    return node["metadata"]["name"], str(ipv4[0])


def calico_container(daemonset):
    containers = daemonset["spec"]["template"]["spec"]["containers"]
    matches = [c for c in containers if c["name"] == "calico-node"]
    if len(matches) != 1:
        raise RuntimeError("expected exactly one calico-node container")
    return matches[0]


def reconcile(daemonset):
    result = copy.deepcopy(daemonset)
    container = calico_container(result)
    env = container.setdefault("env", [])
    for name, value in DESIRED.items():
        matches = [e for e in env if e["name"] == name]
        if len(matches) > 1 or (matches and "valueFrom" in matches[0]):
            raise RuntimeError("ambiguous Calico environment entry: " + name)
        if matches:
            matches[0]["value"] = value
        else:
            env.append({"name": name, "value": value})
    return result


def reconcile_manifest(document):
    result = copy.deepcopy(document)
    resources = result["items"] if result.get("kind") == "List" else [result]
    matches = [r for r in resources if r.get("kind") == "DaemonSet"
               and r.get("metadata", {}).get("name") == "calico-node"
               and r.get("metadata", {}).get("namespace") == "kube-system"]
    if len(matches) != 1:
        raise RuntimeError("saved MicroK8s manifest must contain exactly one kube-system/calico-node DaemonSet")
    target = matches[0]
    updated = reconcile(target)
    target.clear()
    target.update(updated)
    return result


def render_manifest(original, saved):
    # MicroK8s also edits this file with text-based upgrade/join helpers. Keep
    # its YAML formatting, comments, and unrelated resources byte-for-byte.
    text = original.decode("utf-8")
    resources = saved["items"]
    target = next(r for r in resources if r.get("kind") == "DaemonSet"
                  and r.get("metadata", {}).get("name") == "calico-node"
                  and r.get("metadata", {}).get("namespace") == "kube-system")
    values = {e["name"]: e.get("value") for e in calico_container(target).get("env", [])}
    for name, value in DESIRED.items():
        if values.get(name) == value:
            continue
        pattern = re.compile(r'(?m)^([ \t]*-[ \t]+name:[ \t]*["\x27]?' + name
                             + r'["\x27]?[ \t]*\n[ \t]+value:[ \t]*)[^\n]*$')
        if len(pattern.findall(text)) != 1:
            raise RuntimeError("unrecognized saved Calico YAML environment layout: " + name)
        text = pattern.sub(lambda match: match.group(1) + json.dumps(value), text)
    return text.encode("utf-8")


def persist(path, original, updated):
    # Preserve an exact recovery copy before replacing the saved manifest.
    if path.is_symlink() or not stat.S_ISREG(path.stat().st_mode):
        raise RuntimeError("saved CNI manifest must be a regular file, not a symlink")
    if path.read_bytes() != original:
        raise RuntimeError("saved CNI manifest changed during Calico preflight")
    backup = path.with_name(path.name + ".dante-backup-" + hashlib.sha256(original).hexdigest())
    try:
        with backup.open("xb") as stream:
            os.fchmod(stream.fileno(), 0o600)
            stream.write(original)
    except FileExistsError:
        if backup.is_symlink() or backup.read_bytes() != original:
            raise RuntimeError("conflicting saved CNI manifest backup")
    metadata = path.stat()
    fd, temporary = tempfile.mkstemp(prefix=".dante-calico-", dir=path.parent)
    try:
        with os.fdopen(fd, "wb") as stream:
            os.fchmod(stream.fileno(), stat.S_IMODE(metadata.st_mode))
            os.fchown(stream.fileno(), metadata.st_uid, metadata.st_gid)
            stream.write(updated)
        os.replace(temporary, path)
    finally:
        if os.path.exists(temporary):
            os.unlink(temporary)
    return backup


def configure(microk8s, timeout, manifest=MANIFEST):
    def kubectl(*args):
        return subprocess.check_output([microk8s, "kubectl", "--request-timeout=30s", *args], text=True, timeout=timeout)

    def get(*args):
        return json.loads(kubectl("get", *args, "-o", "json"))

    name, address = node_identity(get("nodes"))
    interfaces = json.loads(subprocess.check_output(["ip", "-j", "address", "show"], text=True, timeout=30))
    if not any(a.get("local") == address for interface in interfaces for a in interface.get("addr_info", [])):
        raise RuntimeError("Kubernetes InternalIP is not assigned to this MicroK8s host")
    if manifest.is_symlink() or not stat.S_ISREG(manifest.stat().st_mode):
        raise RuntimeError("saved CNI manifest must be a regular file, not a symlink")
    original = manifest.read_bytes()
    # Use kubectl's YAML parser without requiring a host PyYAML installation.
    saved = manifest_documents(kubectl("create", "--dry-run=client", "--validate=false", "-f", str(manifest), "-o", "json"))
    updated = reconcile_manifest(saved)
    rendered = render_manifest(original, saved) if updated != saved else original
    live = get("daemonset", "calico-node", "-n", "kube-system")
    desired_live = reconcile(live)
    if updated != saved:
        print("DANTE_NICO_CALICO_BACKUP=" + str(persist(manifest, original, rendered)), flush=True)
    if desired_live != live:
        container = calico_container(desired_live)
        patch = {"spec": {"template": {"spec": {"containers": [{"name": "calico-node", "env": container["env"]}]}}}}
        kubectl("patch", "daemonset", "calico-node", "-n", "kube-system", "--type=strategic", "-p", json.dumps(patch))
    kubectl("rollout", "status", "daemonset/calico-node", "-n", "kube-system", "--timeout=" + str(timeout) + "s")
    kubectl("wait", "--for=condition=Ready", "node/" + name, "--timeout=" + str(timeout) + "s")
    deadline = time.monotonic() + timeout
    while True:
        nodes = get("nodes")
        if node_identity(nodes) != (name, address):
            raise RuntimeError("Kubernetes node identity changed during Calico setup")
        configured = calico_container(get("daemonset", "calico-node", "-n", "kube-system"))
        values = {e["name"]: e.get("value") for e in configured.get("env", [])}
        if any(values.get(key) != value for key, value in DESIRED.items()):
            raise RuntimeError("Calico configuration changed during setup")
        # MicroK8s uses Calico's Kubernetes datastore. Calico stores its Node
        # IPv4 address on the core Kubernetes Node, not a nodes CRD. Wait for
        # that annotation to converge after the daemonset rollout.
        actual = nodes["items"][0]["metadata"].get("annotations", {}).get("projectcalico.org/IPv4Address", "")
        if actual and str(ipaddress.ip_interface(actual).ip) == address:
            break
        if time.monotonic() >= deadline:
            raise RuntimeError("Calico node IPv4 did not converge to Kubernetes InternalIP")
        time.sleep(2)
    print("DANTE_NICO_CALICO_AUTODETECTION=" + METHOD)
    print("DANTE_NICO_CALICO_NODE_IP=" + address)


if __name__ == "__main__":
    configure(sys.argv[1], int(sys.argv[2]))
