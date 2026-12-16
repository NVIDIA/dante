# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Bind a stock software service to its modeled DPU in a Spark2 tenant cluster."""
import argparse
import hashlib
import ipaddress
import json
import subprocess


PORTS = {"doca-hbn": 8765, "carbide-fmds": 50052, "carbide-dhcp-server": 10079}
OWNER = "dsx.nvidia.com/simulated-fleet"
SERIAL = "dsx.nvidia.com/device-serial"
MANAGER = "devlab.dsx.nvidia.com"


def bind(kube, cluster, namespace, fleet, node, serial, component, address):
    def get(kind, name):
        text = subprocess.check_output([*kube, "get", kind, name, "--ignore-not-found", "-o", "json"], text=True)
        return json.loads(text) if text.strip() else None

    worker = get("node", node)
    if (not worker or worker["metadata"].get("deletionTimestamp") or
            worker["metadata"].get("labels", {}).get(OWNER) != fleet or
            worker["metadata"].get("annotations", {}).get(SERIAL) != serial):
        raise ValueError("tenant node does not match the selected fleet and DPU serial")
    addr = ipaddress.IPv4Address(address)
    if addr.is_multicast or addr.is_loopback or addr.is_unspecified or addr.is_link_local:
        raise ValueError("expected a routable software service endpoint")
    service = cluster + "-" + component
    port = {"name": "api", "port": PORTS[component], "protocol": "TCP"}
    svc = get("service", service)
    if not svc:
        body = {"apiVersion": "v1", "kind": "Service",
                "metadata": {"name": service, "namespace": namespace, "labels": {OWNER: fleet}},
                "spec": {"type": "ClusterIP", "internalTrafficPolicy": "Local", "ports": [port]}}
        result = subprocess.run([*kube, "create", "-f", "-"], input=json.dumps(body), text=True, stderr=subprocess.PIPE)
        svc = get("service", service)
        if not svc:
            result.check_returncode()
            raise RuntimeError("registration Service disappeared after creation")
    spec = svc["spec"]
    if (svc["metadata"].get("labels", {}).get(OWNER) != fleet or spec.get("type") != "ClusterIP" or
            spec.get("clusterIP") in (None, "None") or spec.get("selector") or
            spec.get("internalTrafficPolicy") != "Local" or len(spec["ports"]) != 1 or
            any(spec["ports"][0].get(k) != v for k, v in port.items())):
        raise ValueError("service is not the selected fleet's node-local registration endpoint")
    # One independently replaceable slice per tray. kube-proxy only delivers
    # traffic from that DPU to its own backing process, including during rollout.
    name = component + "-" + hashlib.sha256((fleet + "/" + node).encode()).hexdigest()[:16]
    labels = {OWNER: fleet, "kubernetes.io/service-name": service, "endpointslice.kubernetes.io/managed-by": MANAGER}
    owner = {"apiVersion": "v1", "kind": "Service", "name": service, "uid": svc["metadata"]["uid"]}
    meta = {"name": name, "namespace": namespace, "labels": labels, "annotations": {SERIAL: serial}, "ownerReferences": [owner]}
    endpoint = {"addresses": [str(addr)], "nodeName": node, "conditions": {"ready": True}}
    current = get("endpointslice", name)
    if current:
        old = current["metadata"]
        if (any(old.get("labels", {}).get(k) != v for k, v in labels.items()) or
                old.get("annotations", {}).get(SERIAL) != serial or
                not any(r.get("uid") == owner["uid"] for r in old.get("ownerReferences", []))):
            raise ValueError("endpoint slice belongs to another registration service or tray")
        meta["resourceVersion"] = old["resourceVersion"]
    body = {"apiVersion": "discovery.k8s.io/v1", "kind": "EndpointSlice", "metadata": meta,
            "addressType": "IPv4", "ports": [port], "endpoints": [endpoint]}
    subprocess.run([*kube, "replace" if current else "create", "-f", "-"], input=json.dumps(body), text=True, check=True)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    for arg in ("kubeconfig", "cluster", "namespace", "fleet", "node", "serial", "address"):
        parser.add_argument("--" + arg, required=True)
    parser.add_argument("--component", required=True, choices=PORTS)
    args = parser.parse_args()
    bind(["kubectl", "--kubeconfig", args.kubeconfig, "-n", args.namespace], args.cluster, args.namespace,
         args.fleet, args.node, args.serial, args.component, args.address)
