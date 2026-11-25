#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Copy an existing host mirror Secret into explicitly selected tenant namespaces."""
import base64
import copy
import json
import os
import subprocess
import sys

OWNER = "dante.nvidia.com/tenant-image-secret-source"
REFLECTOR = "reflector.v1.k8s.emberstack.com/"


def request(command, args, payload=None):
    try:
        result = subprocess.run(command + args, input=None if payload is None else json.dumps(payload),
                                text=True, capture_output=True, timeout=30)
    except (OSError, subprocess.TimeoutExpired):
        raise RuntimeError("tenant image credential Kubernetes request failed") from None
    if result.returncode:
        # API errors can echo Secret payloads. Do not expose stdout/stderr.
        raise RuntimeError("tenant image credential Kubernetes request failed")
    try:
        return json.loads(result.stdout) if result.stdout.strip() else None
    except ValueError:
        raise RuntimeError("tenant image credential Kubernetes response is invalid") from None


def get(command, kind, name, namespace=None):
    args = [] if namespace is None else ["-n", namespace]
    return request(command, args + ["get", kind, name, "--ignore-not-found", "-o", "json"])


def identity(command):
    try:
        config = request(command, ["config", "view", "--minify", "-o", "json"])
        server = config["clusters"][0]["cluster"]["server"].rstrip("/")
        uid = get(command, "namespace", "kube-system")["metadata"]["uid"]
        if not server or not uid:
            raise ValueError()
        return server, uid
    except (KeyError, IndexError, TypeError, ValueError):
        raise RuntimeError("cannot establish host and tenant cluster identities") from None


def credential(secret):
    try:
        if secret.get("type") != "kubernetes.io/dockerconfigjson":
            raise ValueError()
        value = json.loads(base64.b64decode(secret["data"][".dockerconfigjson"], validate=True))
        if not isinstance(value, dict) or not value.get("auths"):
            raise ValueError()
        return value
    except (KeyError, TypeError, AttributeError, ValueError):
        raise RuntimeError("mirror Secret must contain a Docker registry credential") from None


def bootstrap(host, tenant, source_namespace, secret_name, namespaces, reflector_source, reflector_namespaces):
    host_server, host_uid = identity(host)
    tenant_server, tenant_uid = identity(tenant)
    if host_server == tenant_server or host_uid == tenant_uid:
        raise RuntimeError("tenant kubeconfig points at the host cluster; refusing image credential copies")
    source = get(host, "secret", secret_name, source_namespace)
    expected = credential(source)
    source_data = {".dockerconfigjson": source["data"][".dockerconfigjson"]}
    owner = host_uid + "/" + source_namespace + "/" + secret_name
    operations = []
    # Preflight every destination before creating namespaces or copying data.
    for namespace in sorted(set(namespaces) | {"kube-system"}):
        ns = get(tenant, "namespace", namespace)
        if ns is None:
            operations.append(("create", {"apiVersion": "v1", "kind": "Namespace", "metadata": {"name": namespace}}))
        existing = get(tenant, "secret", secret_name, namespace) if ns is not None else None
        annotations = {OWNER: owner}
        if namespace == reflector_source and namespace in namespaces:
            annotations.update({REFLECTOR + "reflection-allowed": "true",
                                REFLECTOR + "reflection-allowed-namespaces": reflector_namespaces,
                                REFLECTOR + "reflection-auto-enabled": "true",
                                REFLECTOR + "reflection-auto-namespaces": reflector_namespaces})
        desired = {"apiVersion": "v1", "kind": "Secret", "type": source["type"], "data": source_data,
                   "metadata": {"name": secret_name, "namespace": namespace, "annotations": annotations,
                                "labels": {"app.kubernetes.io/managed-by": "dante"}}}
        if existing is None:
            operations.append(("create", desired))
            continue
        meta = existing.get("metadata", {})
        try:
            matches = credential(existing) == expected
        except RuntimeError:
            matches = False
        reflection_matches = all(meta.get("annotations", {}).get(k) == v for k, v in annotations.items() if k != OWNER)
        if matches and reflection_matches:
            continue
        if meta.get("annotations", {}).get(OWNER) != owner or meta.get("labels", {}).get("app.kubernetes.io/managed-by") != "dante":
            raise RuntimeError("conflicting unmanaged tenant mirror Secret in namespace " + namespace)
        if existing.get("immutable") or not meta.get("resourceVersion"):
            raise RuntimeError("tenant mirror Secret cannot be safely updated in namespace " + namespace)
        updated = copy.deepcopy(existing)
        updated["type"] = source["type"]
        updated["data"] = source_data
        updated["metadata"].setdefault("annotations", {}).update(annotations)
        operations.append(("replace", updated))
    for operation, obj in operations:
        request(tenant, [operation, "-f", "-", "-o", "json"], obj)
    print("tenant mirror Secret ready in " + str(len(set(namespaces) | {"kube-system"})) + " selected namespaces")


if __name__ == "__main__":
    try:
        bootstrap(["microk8s", "kubectl"], ["microk8s", "kubectl", "--kubeconfig", os.environ["DANTE_TENANT_KUBECONFIG"]],
                  os.environ["DANTE_TENANT_NAMESPACE"], os.environ["DANTE_IMAGE_SECRET"],
                  json.loads(os.environ["DANTE_IMAGE_SECRET_NAMESPACES"]),
                  os.environ["DANTE_IMAGE_REFLECTOR_SOURCE"], os.environ["DANTE_IMAGE_REFLECTOR_NAMESPACES"])
    except RuntimeError as error:
        print(str(error), file=sys.stderr)
        sys.exit(1)
