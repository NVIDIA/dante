# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Preserve the selected NICo DPF 1.34 kubelet contract across Kamaji upgrades.

The compatibility operations follow NVIDIA's DPF Kamaji cluster manager.
Only the selected chart's missing JSON-patch schema property is added. The
tenant's actual generated configuration must pass verification; an accepted
TenantControlPlane patch is not proof that the operator uploaded it.
"""
import base64
import copy
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import tempfile
import time
from urllib.parse import urlsplit

import yaml

CRD = "tenantcontrolplanes.kamaji.clastix.io"
DPF_CRD = "dpuclusters.provisioning.dpu.nvidia.com"
CLUSTER = "carbide-dpf-cluster"
DPF_API = "provisioning.dpu.nvidia.com/v1alpha1"
TCP_API = "kamaji.clastix.io/v1alpha1"
PATCH_FIELD = "configurationJSONPatches"
REMOVED = ("crashLoopBackOff", "imagePullCredentialsVerificationPolicy")
GATES = ("KubeletCrashLoopBackOffMax", "KubeletEnsureSecretPulledImages")


def guards(value):
    metadata = value["metadata"]
    if not metadata.get("uid") or not metadata.get("resourceVersion"):
        raise ValueError("Kamaji resource is missing concurrency metadata")
    return [{"op": "test", "path": "/metadata/uid", "value": metadata["uid"]},
            {"op": "test", "path": "/metadata/resourceVersion", "value": metadata["resourceVersion"]}]


def schema_plan(selected, existing):
    if selected.get("kind") != "CustomResourceDefinition" or selected.get("metadata", {}).get("name") != CRD:
        raise ValueError("Selected chart has an unexpected TenantControlPlane CRD")
    versions = [v for v in selected["spec"]["versions"] if v.get("storage")]
    if len(versions) != 1 or not versions[0].get("served"):
        raise ValueError("Selected TenantControlPlane CRD requires one served storage version")
    version = versions[0]
    path = ("schema", "openAPIV3Schema", "properties", "spec", "properties", "kubernetes", "properties", "kubelet", "properties")
    wanted = version
    for key in path:
        wanted = wanted[key]
    if PATCH_FIELD not in wanted:
        return False, []  # Older selected Kamaji charts retain their existing contract.
    field = wanted[PATCH_FIELD]
    if field.get("type") != "array" or field.get("items", {}).get("type") != "object":
        raise ValueError("Selected kubelet JSON-patch schema is incompatible")
    if existing is None:
        return True, []  # Helm installs the selected CRD on a fresh deployment.
    if existing.get("kind") != "CustomResourceDefinition" or existing.get("metadata", {}).get("name") != CRD or existing["spec"]["group"] != selected["spec"]["group"]:
        raise ValueError("Existing TenantControlPlane CRD identity differs from selected chart")
    matches = [(i, v) for i, v in enumerate(existing["spec"]["versions"]) if v["name"] == version["name"]]
    if len(matches) != 1 or not matches[0][1].get("served") or not matches[0][1].get("storage"):
        raise ValueError("Existing TenantControlPlane storage version is incompatible")
    index, present = matches[0]
    for key in path:
        present = present[key]
    if PATCH_FIELD in present:
        if present[PATCH_FIELD] != field:
            raise ValueError("Existing kubelet JSON-patch schema conflicts with selected chart")
        return True, []
    pointer = f"/spec/versions/{index}/" + "/".join(path) + "/" + PATCH_FIELD
    return True, guards(existing) + [{"op": "add", "path": pointer, "value": copy.deepcopy(field)}]


def owned_tcp(cluster, tcp, namespace):
    if cluster.get("kind") != "DPUCluster" or cluster.get("apiVersion") != DPF_API:
        raise ValueError("Unexpected NICo DPUCluster identity")
    cm = cluster["metadata"]
    tm = tcp["metadata"]
    if cm.get("name") != CLUSTER or cm.get("namespace") != namespace or not cm.get("uid") or cm.get("deletionTimestamp"):
        raise ValueError("NICo DPUCluster is missing, deleting, or outside the selected namespace")
    if tcp.get("kind") != "TenantControlPlane" or tcp.get("apiVersion") != TCP_API or tm.get("name") != CLUSTER or tm.get("namespace") != namespace or tm.get("deletionTimestamp"):
        raise ValueError("Unexpected NICo TenantControlPlane identity")
    owners = [o for o in tm.get("ownerReferences", []) if o.get("kind") == "DPUCluster"]
    # DPF uses SetOwnerReference, not SetControllerReference.
    if len(owners) != 1 or any(owners[0].get(k) != v for k, v in {"apiVersion": DPF_API, "name": CLUSTER, "uid": cm["uid"]}.items()):
        raise ValueError("TenantControlPlane is not owned by the selected NICo DPUCluster UID")
    if tm.get("labels", {}).get("dpu.nvidia.com/cluster") != CLUSTER:
        raise ValueError("TenantControlPlane DPUCluster label differs")
    guards(tcp)
    return re.fullmatch(r"v?1\.34\.\d+(?:[-+][0-9A-Za-z.-]+)?", tcp["spec"]["kubernetes"]["version"]) is not None


def merge_patches(existing, generated_gates):
    """Preserve disjoint operations and explicit custom feature-gate values.

    General JSON-patch program rewriting is deliberately unsupported: ambiguous
    operations touching the protected fields fail before any Kubernetes write.
    """
    if not isinstance(existing, list) or not isinstance(generated_gates, dict):
        raise ValueError("Kubelet patches and generated feature gates have incompatible types")
    result = copy.deepcopy(existing)
    gates = copy.deepcopy(generated_gates)
    seen_removals = set()
    gate_index = None
    protected = ["/" + name for name in (*REMOVED, "featureGates")]
    for index, op in enumerate(result):
        if not isinstance(op, dict) or op.get("op") not in ("add", "remove", "replace", "move", "copy", "test") or not isinstance(op.get("path"), str):
            raise ValueError("Invalid custom kubelet JSON patch")
        if op["op"] in ("add", "replace", "test") and "value" not in op or op["op"] in ("move", "copy") and "from" not in op:
            raise ValueError("Custom kubelet JSON patch is missing an operation argument")
        pointer = op["path"]
        for source in (pointer, op.get("from")):
            if source is None:
                continue
            if not isinstance(source, str) or source in ("", "/") or not source.startswith("/") or re.search(r"~(?![01])", source):
                raise ValueError("Custom kubelet patch has an invalid or ambiguous JSON pointer")
        touches = lambda p: any(p == key or p.startswith(key + "/") for key in protected)
        if op.get("from") is not None and touches(op["from"]):
            raise ValueError("Custom kubelet patch reads a compatibility-owned field")
        if pointer in ("/" + name for name in REMOVED):
            if op != {"op": "remove", "path": pointer} or pointer in seen_removals:
                raise ValueError("Custom kubelet patch conflicts at " + pointer)
            seen_removals.add(pointer)
        elif pointer == "/featureGates":
            if gate_index is not None or op.get("op") != "add" or not isinstance(op.get("value"), dict) or set(op) != {"op", "path", "value"}:
                raise ValueError("Custom kubelet featureGates operation requires explicit review")
            gate_index = index
            gates.update(op["value"])
        elif touches(pointer):
            raise ValueError("Custom kubelet patch conflicts at " + pointer)
    if any(not isinstance(value, bool) for value in gates.values()):
        raise ValueError("Kubelet feature-gate values must be booleans")
    for gate in GATES:
        if gates.get(gate, False) is not False:
            raise ValueError("Custom kubelet feature gate conflicts: " + gate)
        gates[gate] = False
    for name in REMOVED:
        if "/" + name not in seen_removals:
            result.append({"op": "remove", "path": "/" + name})
    gate_op = {"op": "add", "path": "/featureGates", "value": gates}
    if gate_index is None:
        result.append(gate_op)
    else:
        result[gate_index] = gate_op
    return result


def generated_configuration(configmap):
    if configmap.get("kind") != "ConfigMap" or configmap.get("metadata", {}).get("name") != "kubelet-config" or configmap["metadata"].get("namespace") != "kube-system":
        raise ValueError("Unexpected tenant kubelet ConfigMap identity")
    value = yaml.safe_load(configmap["data"]["kubelet"])
    if not isinstance(value, dict) or value.get("kind") != "KubeletConfiguration" or value.get("apiVersion") != "kubelet.config.k8s.io/v1beta1":
        raise ValueError("Tenant kubelet ConfigMap contains an unexpected configuration")
    return value


def verify_generated(configmap, expected_gates):
    value = generated_configuration(configmap)
    # Go's YAML encoder can retain zero-value fields after JSON-patch removal.
    # The real DPF kubelet1.34 accepts these empty defaults, not nonzero values.
    if value.get("crashLoopBackOff") not in (None, {}) or value.get("imagePullCredentialsVerificationPolicy", "") != "":
        return False
    gates = value.get("featureGates", {})
    return isinstance(gates, dict) and all(gates.get(k) is v for k, v in expected_gates.items())


def kube(arguments, payload=None):
    command = ["microk8s", "kubectl", *arguments]
    result = subprocess.run(command, input=payload, text=True, stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=45)
    if result.returncode:
        # Kubernetes errors can include credential-bearing request details.
        raise RuntimeError("Kamaji DPF compatibility Kubernetes command failed")
    return json.loads(result.stdout) if result.stdout.strip() else None


def get(kind, name, namespace=None):
    return kube((["-n", namespace] if namespace else []) + ["get", kind, name, "--ignore-not-found", "-o", "json"])


def tenant_configuration(tcp, namespace):
    secret = get("secret", CLUSTER + "-admin-kubeconfig", namespace)
    if not secret:
        raise ValueError("NICo DPF admin kubeconfig is missing")
    owners = [owner for owner in secret["metadata"].get("ownerReferences", []) if owner.get("kind") == "TenantControlPlane"]
    if len(owners) != 1 or any(owners[0].get(key) != value for key, value in {"apiVersion": TCP_API, "name": CLUSTER, "uid": tcp["metadata"]["uid"]}.items()):
        raise ValueError("NICo DPF admin kubeconfig is not owned by the selected TenantControlPlane UID")
    data = secret.get("data", {})
    key = "super-admin.conf" if "super-admin.conf" in data else "admin.conf"
    configuration = base64.b64decode(data[key], validate=True).decode()
    parsed = yaml.safe_load(configuration)
    contexts = [c for c in parsed.get("contexts", []) if c.get("name") == parsed.get("current-context")]
    if len(contexts) != 1:
        raise ValueError("NICo DPF admin kubeconfig context is ambiguous")
    clusters = [c for c in parsed.get("clusters", []) if c.get("name") == contexts[0]["context"]["cluster"]]
    if len(clusters) != 1:
        raise ValueError("NICo DPF admin kubeconfig cluster is ambiguous")
    server = urlsplit(clusters[0]["cluster"]["server"])
    network = tcp["spec"]["networkProfile"]
    if server.scheme != "https" or server.hostname != network["address"] or server.port != network["port"] or server.username or server.password:
        raise ValueError("NICo DPF admin kubeconfig endpoint differs from its TenantControlPlane")
    host_uid = get("namespace", "kube-system")["metadata"]["uid"]
    tenant = ["--kubeconfig=/dev/stdin"]
    tenant_uid = kube(tenant + ["get", "namespace", "kube-system", "-o", "json"], configuration)["metadata"]["uid"]
    if not host_uid or not tenant_uid or host_uid == tenant_uid:
        raise ValueError("NICo DPF kubeconfig resolves to the host cluster")
    return kube(tenant + ["-n", "kube-system", "get", "configmap", "kubelet-config", "-o", "json"], configuration)


def save_private(path, value):
    path = Path(path)
    if path.is_symlink() or path.exists():
        raise ValueError("Refusing an existing Kamaji compatibility proof file")
    with os.fdopen(os.open(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600), "w") as stream:
        json.dump(value, stream)


def operator_snapshot(deployment, namespace):
    if deployment is None:
        return None
    metadata = deployment["metadata"]
    annotations = metadata.get("annotations", {})
    if deployment.get("apiVersion") != "apps/v1" or deployment.get("kind") != "Deployment" or metadata.get("name") != "kamaji" or metadata.get("namespace") != namespace or metadata.get("deletionTimestamp"):
        raise ValueError("Unexpected Kamaji operator Deployment identity")
    if annotations.get("meta.helm.sh/release-name") != "kamaji" or annotations.get("meta.helm.sh/release-namespace") != namespace or metadata.get("labels", {}).get("app.kubernetes.io/managed-by") != "Helm":
        raise ValueError("Kamaji operator Deployment is not owned by the selected Helm release")
    guards(deployment)
    template = json.dumps(deployment["spec"]["template"], sort_keys=True, separators=(",", ":")).encode()
    return {"uid": metadata["uid"], "template_sha256": hashlib.sha256(template).hexdigest()}


def apply_guarded(kind, name, before, operations, namespace=None):
    if not operations:
        return before
    args = (["-n", namespace] if namespace else []) + ["patch", kind, name, "--type=json", "--patch-file=/dev/stdin", "-o", "json"]
    payload = json.dumps(operations)
    dry = kube([*args, "--dry-run=server"], payload)
    expected = copy.deepcopy(before)
    for operation in operations:
        if operation["op"] == "test":
            continue
        if operation["op"] != "add" or not operation["path"].startswith("/spec/"):
            raise ValueError("Unexpected Kamaji compatibility mutation")
        segments = operation["path"].split("/")[1:]
        target = expected
        for segment in segments[:-1]:
            target = target[int(segment)] if isinstance(target, list) else target[segment]
        target[segments[-1]] = copy.deepcopy(operation["value"])
    # Reject field pruning or admission changes outside the exact additions.
    if dry["metadata"]["uid"] != before["metadata"]["uid"] or dry["spec"] != expected["spec"]:
        raise ValueError("Kamaji server dry-run pruned compatibility fields or changed unrelated spec")
    directory = Path.home() / ".dante/vmaas/kamaji-crd-backups"
    directory.mkdir(parents=True, exist_ok=True, mode=0o700)
    fd, backup = tempfile.mkstemp(prefix=before["metadata"]["uid"] + "-", suffix=".json", dir=directory)
    with os.fdopen(fd, "w") as stream:
        json.dump(before, stream)
    after = kube(args, payload)
    if after["metadata"]["uid"] != before["metadata"]["uid"] or after["spec"] != expected["spec"]:
        raise ValueError("Kamaji compatibility apply changed outside its reviewed spec")
    return after


def prepare(directory, namespace, state_file):
    selected = yaml.safe_load((Path(directory) / "kamaji.clastix.io_tenantcontrolplanes.yaml").read_text())
    existing = get("crd", CRD)
    capable, schema_operations = schema_plan(selected, existing)
    state = {"namespace": namespace, "required": False}
    # Absence is a valid standalone VMaaS installation; other API errors fail.
    cluster = get("dpucluster", CLUSTER, namespace) if get("crd", DPF_CRD) else None
    tcp = get("tenantcontrolplane", CLUSTER, namespace) if cluster else None
    if cluster and tcp is None:
        raise ValueError("NICo DPUCluster has no TenantControlPlane; finish NICo before upgrading Kamaji")
    if tcp and owned_tcp(cluster, tcp, namespace) and capable:
        if existing is None:
            raise ValueError("Existing NICo TenantControlPlane has no CRD")
        generated = generated_configuration(tenant_configuration(tcp, namespace))
        patches = merge_patches(tcp["spec"]["kubernetes"]["kubelet"].get(PATCH_FIELD, []), generated.get("featureGates") or {})
        expected_gates = next(p["value"] for p in patches if p["path"] == "/featureGates")
        state.update({"required": True, "cluster_uid": cluster["metadata"]["uid"], "tcp_uid": tcp["metadata"]["uid"], "patches": patches, "expected_gates": expected_gates,
                      "operator": operator_snapshot(get("deployment", "kamaji", namespace), namespace)})
    # All ownership/custom-patch planning above completes before the first write.
    apply_guarded("crd", CRD, existing, schema_operations)
    if state["required"]:
        old = tcp["spec"]["kubernetes"]["kubelet"].get(PATCH_FIELD, [])
        operations = [] if old == patches else guards(tcp) + [{"op": "add", "path": "/spec/kubernetes/kubelet/" + PATCH_FIELD, "value": patches}]
        apply_guarded("tenantcontrolplane", CLUSTER, tcp, operations, namespace)
    save_private(state_file, state)


def read_target(state):
    namespace = state["namespace"]
    cluster = get("dpucluster", CLUSTER, namespace)
    tcp = get("tenantcontrolplane", CLUSTER, namespace)
    if not cluster or not tcp or not owned_tcp(cluster, tcp, namespace) or cluster["metadata"]["uid"] != state["cluster_uid"] or tcp["metadata"]["uid"] != state["tcp_uid"]:
        raise ValueError("NICo DPF ownership/version changed during Kamaji upgrade")
    if tcp["spec"]["kubernetes"]["kubelet"].get(PATCH_FIELD) != state["patches"]:
        raise ValueError("NICo DPF kubelet patches changed during Kamaji upgrade")
    return tcp


def refresh(state_file):
    state = json.loads(Path(state_file).read_text())
    if not state["required"]:
        return
    tcp = read_target(state)
    namespace = state["namespace"]
    deployment = get("deployment", "kamaji", namespace)
    current = operator_snapshot(deployment, namespace)
    if current is None:
        raise ValueError("Kamaji operator Deployment is missing after Helm upgrade")
    previous = state["operator"]
    if previous is None:
        return  # A fresh Helm install starts the producer after schema preparation.
    if current["uid"] != previous["uid"]:
        raise ValueError("Kamaji operator Deployment UID changed during upgrade")
    if current["template_sha256"] != previous["template_sha256"]:
        return  # Normal Helm rollout will refresh the producer; readiness follows.
    if verify_generated(tenant_configuration(tcp, namespace), state["expected_gates"]):
        return  # Healthy idempotent runs never restart the operator.
    # Covers a same-version schema repair and retry after an interrupted repair:
    # accepted TCP patches can coexist with an old in-memory producer cache.
    # Refresh only this Helm-owned Deployment, once in the invocation, without
    # changing tenant control planes, their Pods, or any guest configuration.
    template = deployment["spec"]["template"]
    metadata = copy.deepcopy(template.get("metadata", {}))
    annotations = dict(metadata.get("annotations", {}))
    token = hashlib.sha256(json.dumps({"template": current["template_sha256"], "patches": state["patches"]}, sort_keys=True).encode()).hexdigest()
    annotations["dante.nvidia.com/kamaji-dpf-kubelet-refresh"] = token
    metadata["annotations"] = annotations
    operations = guards(deployment) + [{"op": "add", "path": "/spec/template/metadata", "value": metadata}]
    apply_guarded("deployment", "kamaji", deployment, operations, namespace)
    print("Kamaji: refreshed the selected operator after unchanged Helm rollout and stale DPF kubelet output")


def verify(state_file, timeout=300):
    state = json.loads(Path(state_file).read_text())
    if not state["required"]:
        return
    namespace = state["namespace"]
    deadline = time.monotonic() + timeout
    while True:
        tcp = read_target(state)
        if verify_generated(tenant_configuration(tcp, namespace), state["expected_gates"]):
            print("Kamaji: verified generated NICo DPF Kubernetes1.34 kubelet compatibility")
            return
        if time.monotonic() >= deadline:
            raise RuntimeError("Kamaji did not upload compatible NICo DPF kubelet configuration; accepted TCP patches alone do not prove readiness")
        time.sleep(min(5, max(0, deadline - time.monotonic())))


if __name__ == "__main__":
    try:
        if sys.argv[1] == "prepare":
            prepare(sys.argv[2], sys.argv[3], sys.argv[4])
        elif sys.argv[1] == "refresh":
            refresh(sys.argv[2])
        elif sys.argv[1] == "verify":
            verify(sys.argv[2])
        else:
            raise ValueError("Unknown Kamaji compatibility mode")
    except Exception as exc:
        # Avoid echoing source objects, kubeconfigs, or raw subprocess errors.
        message = str(exc) if isinstance(exc, (ValueError, RuntimeError)) else "Kamaji DPF compatibility preparation or verification failed"
        raise SystemExit(message)
