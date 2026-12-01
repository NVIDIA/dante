# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Configure stock DPF's HTTPS-only chart reader for a private development registry."""

import argparse
import base64
import json
import subprocess
from urllib.parse import urlsplit


def configure(args):
    cfg = json.loads(base64.b64decode(args.config))
    namespace, fleet = cfg["namespace"], cfg["fleet"]
    label = {"dante.nvidia.com/simulator-fleet": fleet}
    name = "mirage-chart-reader"
    k = ["kubectl"]
    kubeconfig = cfg.get("kubeconfig") or args.kubeconfig
    if kubeconfig:
        k.extend(["--kubeconfig", kubeconfig])
    k.extend(["-n", namespace])

    def call(*argv, data=None):
        return subprocess.check_output(
            [*k, *argv], input=json.dumps(data).encode() if data is not None else None
        )

    def get(kind, resource):
        return json.loads(call("get", kind, resource, "--ignore-not-found", "-o", "json") or "null")

    dep = get("deployment", "dpuservice-controller-manager")
    component = "dpuservice-controller-manager"
    if dep and dep["metadata"]["labels"].get("dpu.nvidia.com/component") != component:
        raise ValueError("foreign DPF controller")
    template = dep["spec"]["template"] if dep else {}
    spec = template.get("spec", {})
    marker = "dante.nvidia.com/chart-reader"
    alias_marker = "dante.nvidia.com/chart-reader-alias"
    annotations = template.get("metadata", {}).get("annotations", {})
    owner = annotations.get(marker)
    if owner not in (None, fleet):
        raise ValueError("another fleet owns the DPF chart reader")
    cert = get("certificate", name)
    secret = get("secret", name)
    if cert and cert["metadata"].get("labels", {}).get("dante.nvidia.com/simulator-fleet") != fleet:
        raise ValueError("foreign chart-reader certificate")
    if secret and (
        secret["metadata"].get("annotations", {}).get("cert-manager.io/certificate-name") != name
        or not (cert or secret["metadata"].get("labels", {}).get("dante.nvidia.com/simulator-fleet") == fleet)
    ):
        raise ValueError("foreign chart-reader secret")
    mount = "/etc/ssl/certs/mirage-chart-ca.pem"
    if cfg.get("action") == "detach":
        if owner == fleet:
            # Remove only entries reserved by this fleet. The resourceVersion guards concurrent edits.
            containers = [c for c in spec["containers"] if c["name"] != name]
            (manager,) = [c for c in containers if c["name"] == "manager"]
            manager["volumeMounts"] = [
                m for m in manager.get("volumeMounts", []) if m["name"] != name + "-trust"
            ]
            aliases = spec.get("hostAliases", [])
            for item in aliases:
                if item["ip"] == "127.0.0.1":
                    item["hostnames"] = [h for h in item["hostnames"] if h != annotations.get(alias_marker)]
            changes = {
                "containers": containers,
                "hostAliases": [a for a in aliases if a["hostnames"]],
                "volumes": [v for v in spec.get("volumes", []) if v["name"] not in (name, name + "-trust")],
            }
            patch = {
                "metadata": {"resourceVersion": dep["metadata"]["resourceVersion"]},
                "spec": {
                    "template": {
                        "metadata": {"annotations": {marker: None, alias_marker: None}},
                        "spec": changes,
                    }
                },
            }
            call("patch", "deployment", component, "--type=merge", "--patch-file=/dev/stdin", data=patch)
        if dep and (owner or cert or secret):
            call("rollout", "status", "--timeout=180s", "deploy/" + component)
        for obj, api, resource in (
            (cert, "/apis/cert-manager.io/v1", "certificates"),
            (secret, "/api/v1", "secrets"),
        ):
            if obj:
                current = get(resource, name)
                if not current:
                    continue
                if current["metadata"]["uid"] != obj["metadata"]["uid"]:
                    raise ValueError("chart-reader identity changed during teardown")
                call(
                    "delete",
                    "--raw",
                    f"{api}/namespaces/{namespace}/{resource}/{name}",
                    "-f",
                    "-",
                    data={
                        "apiVersion": "v1",
                        "kind": "DeleteOptions",
                        "preconditions": {
                            key: current["metadata"][key] for key in ("uid", "resourceVersion")
                        },
                    },
                )
        return
    if not dep:
        raise ValueError("selected namespace has no DPF service controller")
    authority = urlsplit("//" + cfg["registry"])
    (manager,) = [c for c in spec["containers"] if c["name"] == "manager"]
    if not (get("issuer", "dpf-provisioning-issuer") or {}).get("spec", {}).get("ca"):
        raise ValueError("DPF provisioning CA issuer is unavailable")
    existing_names = {i["name"] for i in spec.get("volumes", []) + spec["containers"]}
    if owner not in (None, fleet) or (owner is None and existing_names & {name, name + "-trust"}):
        raise ValueError("foreign chart reader attached to DPF")
    for item in spec.get("hostAliases", []):
        if authority.hostname in item["hostnames"] and item["ip"] != "127.0.0.1":
            raise ValueError("DPF chart registry hostname is already assigned")
    if any(
        m.get("mountPath") == mount and m["name"] != name + "-trust" for m in manager.get("volumeMounts", [])
    ):
        raise ValueError("DPF CA mount path is in use")
    if annotations.get(alias_marker) not in (None, authority.hostname):
        raise ValueError("detach the previous chart reader before changing its registry")
    cert = {
        "apiVersion": "cert-manager.io/v1",
        "kind": "Certificate",
        "metadata": {"name": name, "namespace": namespace, "labels": label},
        "spec": {
            "secretName": name,
            "secretTemplate": {"labels": label},
            "dnsNames": [authority.hostname],
            "usages": ["server auth"],
            "issuerRef": {"kind": "Issuer", "name": "dpf-provisioning-issuer"},
        },
    }
    call("apply", "--server-side", "--field-manager=mirage-chart-reader", "-f", "-", data=cert)
    call("wait", "--for=condition=Ready", "--timeout=120s", "certificate/" + name)
    script = base64.b64decode(cfg["script"]).decode()
    sidecar = {
        "name": name,
        "image": cfg["image"],
        "command": ["python3", "-c", script, cfg["endpoint"], str(authority.port)],
        "securityContext": {
            "runAsNonRoot": True,
            "runAsUser": 65532,
            "allowPrivilegeEscalation": False,
            "readOnlyRootFilesystem": True,
            "capabilities": {"drop": ["ALL"]},
        },
        "volumeMounts": [{"name": name, "mountPath": "/mirage-tls", "readOnly": True}],
    }
    # Preserve loopback aliases set by other controllers on this Pod template.
    local_names = {
        n for item in spec.get("hostAliases", []) if item["ip"] == "127.0.0.1" for n in item["hostnames"]
    }
    owned_alias = annotations.get(alias_marker)
    if authority.hostname not in local_names:
        owned_alias = authority.hostname
    aliases = sorted(local_names | {authority.hostname})
    tags = {marker: fleet}
    if owned_alias:
        tags[alias_marker] = owned_alias

    def volume(suffix, keys):
        return {
            "name": name + suffix,
            "secret": {"secretName": name, "items": [{"key": key, "path": key} for key in keys]},
        }

    patch = {
        "metadata": {"resourceVersion": dep["metadata"]["resourceVersion"]},
        "spec": {
            "template": {
                "metadata": {"annotations": tags},
                "spec": {
                    "hostAliases": [{"ip": "127.0.0.1", "hostnames": aliases}],
                    "volumes": [volume("", ["tls.crt", "tls.key"]), volume("-trust", ["ca.crt"])],
                    "containers": [
                        sidecar,
                        {
                            "name": "manager",
                            "volumeMounts": [
                                {
                                    "name": name + "-trust",
                                    "mountPath": mount,
                                    "subPath": "ca.crt",
                                    "readOnly": True,
                                }
                            ],
                        },
                    ],
                },
            }
        },
    }
    call(
        "patch",
        "deployment",
        dep["metadata"]["name"],
        "--type=strategic",
        "--patch-file=/dev/stdin",
        data=patch,
    )
    call("rollout", "status", "--timeout=180s", "deploy/" + dep["metadata"]["name"])


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--kubeconfig")
    parser.add_argument("--config", required=True)
    configure(parser.parse_args())
