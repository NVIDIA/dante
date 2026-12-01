#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Bind a shared workshop agent to its exact DPF devices and isolated tenant Nodes."""
import argparse
import hashlib
import base64
from contextlib import contextmanager
import ipaddress
import json
import ssl
from pathlib import Path
import subprocess
import tempfile
from threading import Thread
from concurrent.futures import ThreadPoolExecutor
from urllib.parse import urlsplit

OWNER = "dsx.nvidia.com/simulated-fleet"
SERIAL = "dsx.nvidia.com/device-serial"


def call(kube, *args, body=None):
    result = subprocess.run([*kube, *args], input=json.dumps(body) if body else None,
                            text=True, capture_output=True)
    if result.returncode:
        # Admission errors can include the rejected object, including its credentials.
        raise RuntimeError(f"kubectl {args[0]} failed (exit {result.returncode})")
    return result.stdout


def get(kube, resource, name=None):
    if name:
        return json.loads(call(kube, "get", resource, name, "--ignore-not-found", "-o", "json") or "null")
    return json.loads(call(kube, "get", resource, "-o", "json"))["items"]


def ensure(kube, kind, name, fleet, *, kubelet_managed=False, **fields):
    api = "rbac.authorization.k8s.io/v1" if "Role" in kind else "v1"
    if kind == "EndpointSlice":
        api = "discovery.k8s.io/v1"
    existing = get(kube, kind, name)
    meta = {"name": name, "labels": {OWNER: fleet}}
    if existing:
        if existing["metadata"].get("labels", {}).get(OWNER) != fleet:
            raise ValueError(f"foreign {kind}/{name}")
        if kind == "Node":
            spec = existing["spec"]
            if ((not kubelet_managed and (not spec.get("unschedulable") or fields["spec"]["taints"][0] not in spec.get("taints", [])))
                    or existing["metadata"].get("annotations", {}).get(SERIAL) != fields["metadata"]["annotations"][SERIAL]):
                raise ValueError(f"Node/{name} lost isolation or identity")
            return
        meta["resourceVersion"] = existing["metadata"]["resourceVersion"]
    meta.update(fields.pop("metadata", {}))
    obj = {"apiVersion": api, "kind": kind, "metadata": meta, **fields}
    if existing and kind == "ServiceAccount":
        return
    call(kube, "replace" if existing else "create", "-f", "-", body=obj)


@contextmanager
def tenant_access(kube, cluster, configfile):
    svc = get(kube, "service", cluster)
    port = next(p["port"] for p in svc["spec"]["ports"] if p["name"] == "kube-apiserver")
    secret = get(kube, "secret", cluster + "-admin-kubeconfig")
    configfile.write_bytes(base64.b64decode(secret["data"]["admin.conf"]))
    configfile.chmod(0o600)
    # Initial writes fetch the tenant API's OpenAPI schema through the
    # management API port-forward. Allow that read to finish before kubectl
    # submits the object; keep schema and server-side validation enabled.
    local = ["kubectl", "--kubeconfig", str(configfile), "--request-timeout=60s"]
    info = json.loads(call(local, "config", "view", "--minify", "--raw", "-o", "json"))["clusters"][0]["cluster"]
    original = urlsplit(info["server"])
    with subprocess.Popen([*kube, "port-forward", "--request-timeout=0", "--address=127.0.0.1", "svc/"+cluster, ":"+str(port)],
                          text=True, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL) as proc:
        try:
            line = proc.stdout.readline()
            if not line.startswith("Forwarding from 127.0.0.1:"):
                raise RuntimeError("tenant API forwarding failed")
            forwarded = int(line.split(" -> ")[0].rsplit(":", 1)[1])
            def drain_forwarder():
                for _ in proc.stdout:
                    pass

            Thread(target=drain_forwarder, daemon=True).start()
            yield [*local, "--server=https://127.0.0.1:"+str(forwarded),
                   "--tls-server-name="+original.hostname], info
        finally:
            proc.terminate()


def verify_access_boundary(kube, fleet, namespace):
    account = fleet + "-node-agent"
    groups = ["system:authenticated", "system:serviceaccounts", "system:serviceaccounts:"+namespace]
    identity = ["--as=system:serviceaccount:"+namespace+":"+account, *["--as-group="+group for group in groups]]
    resource = "nodes"
    checks = [["get", "secrets"], ["list", resource], ["create", resource],
              ["patch", resource+"/unbound-authorization-probe", "--subresource=status"]]
    for check in checks:
        result = subprocess.run([*kube, *identity, "auth", "can-i", *check], text=True, capture_output=True)
        if result.returncode != 1 or result.stdout.strip() != "no":
            raise RuntimeError("cluster did not enforce the simulated agent's access boundary: "+
                               " ".join(check))


def access(kube, names, fleet, namespace, kubelet_managed):
    account = fleet + "-node-agent"
    group = ""
    resource = "nodes"
    ensure(kube, "ServiceAccount", account, fleet, automountServiceAccountToken=False)
    rules = [{"apiGroups": [group], "resources": [resource+suffix], "verbs": [verb], "resourceNames": sorted(names)}
             for suffix, verb in [("", "get"), ("/status", "patch")]]
    if kubelet_managed:
        rules = []
    ensure(kube, "ClusterRole", account, fleet, rules=rules)
    ensure(kube, "ClusterRoleBinding", account, fleet,
           roleRef={"apiGroup": "rbac.authorization.k8s.io", "kind": "ClusterRole", "name": account},
           subjects=[{"kind": "ServiceAccount", "namespace": namespace, "name": account}])
    verify_access_boundary(kube, fleet, namespace)
    if kubelet_managed:
        return ""
    return call(kube, "create", "token", account, "--duration=24h").strip()


def bfb_registry(kube):
    controller = get(kube, "deployment", "dpf-provisioning-controller-manager")
    manager, = [c for c in controller["spec"]["template"]["spec"]["containers"]
                if c["name"] == "manager"]
    options = dict(arg.split("=", 1) for arg in manager.get("args", []) if "=" in arg)
    address = options.get("--bfb-registry-load-balancer-address")
    if address:
        endpoint = urlsplit(address)
        if endpoint.scheme != "http" or not endpoint.hostname or endpoint.username or endpoint.path.strip("/") or endpoint.query or endpoint.fragment:
            raise ValueError("unexpected DPF BFB registry address")
        return endpoint.netloc

    # Stock Redfish provisioning combines the manager's NODE_IP and the
    # bfb-registry Service's allocated NodePort in its SimpleUpdate URI.
    source = next((e for e in manager.get("env", []) if e["name"] == "NODE_IP"), {})
    if (options.get("--dpu-install-interface") != "redfish" or
            source.get("valueFrom", {}).get("fieldRef", {}).get("fieldPath") != "status.hostIP"):
        raise ValueError("cannot resolve the stock Redfish registry from NODE_IP")
    replicas = {rs["metadata"]["uid"] for rs in get(kube, "replicasets")
                if any(o.get("controller") and o["uid"] == controller["metadata"]["uid"]
                       for o in rs["metadata"].get("ownerReferences", []))}
    hosts = {p["status"]["hostIP"] for p in get(kube, "pods")
             if p.get("status", {}).get("hostIP") and not p["metadata"].get("deletionTimestamp")
             and any(o.get("controller") and o["uid"] in replicas for o in p["metadata"].get("ownerReferences", []))}
    if len(hosts) != 1:
        raise ValueError("DPF managers must share one host IP or specify a BFB registry load balancer")
    host = ipaddress.IPv4Address(hosts.pop())
    port = get(kube, "service", "bfb-registry")["spec"]["ports"][0].get("nodePort")
    if not port:
        raise ValueError("DPF bfb-registry Service has no allocated NodePort")
    return f"{host}:{port}"


def prepare_worker_dns(core, tenant, fleet):
    # The stock agent uses carbide-{api,pxe,ntp}.forge. ClusterFirst expands
    # each name to the corresponding Service in the tenant's forge namespace.
    if not get(tenant, "namespace", "forge"):
        ensure(tenant, "Namespace", "forge", fleet)
    scope = [*tenant, "-n", "forge"]
    services = get(core, "services")
    for component, external, port, protocol in [
            ("api", "nico-api-external", 443, "TCP"),
            ("pxe", "nico-pxe-external-80", 80, "TCP"),
            ("ntp", "nico-ntp-external-", 123, "UDP")]:
        addresses = set()
        for svc in services:
            name = svc["metadata"]["name"]
            if name != external and not (component == "ntp" and name.startswith(external)):
                continue
            spec = svc["spec"]
            if (spec.get("selector", {}).get("app.kubernetes.io/name") != "nico-"+component
                    or not any(p["port"] == port and p["protocol"] == protocol for p in spec["ports"])):
                raise ValueError("unexpected site Service configuration for "+name)
            addresses.update(str(ipaddress.IPv4Address(i["ip"])) for i in svc["status"]["loadBalancer"]["ingress"])
        if not addresses:
            raise ValueError("no site load balancer addresses for "+component)
        name = "carbide-"+component
        ports = [{"name": component, "port": port, "protocol": protocol}]
        ensure(scope, "Service", name, fleet, spec={"clusterIP": "None", "ports": ports})
        suffix = "-forge" if component == "api" else "-"+component
        ensure(scope, "EndpointSlice", fleet+suffix, fleet,
               metadata={"labels": {OWNER: fleet, "kubernetes.io/service-name": name,
                                    "endpointslice.kubernetes.io/managed-by": "mirage.dsx.nvidia.com"}},
               addressType="IPv4", ports=ports,
               endpoints=[{"addresses": [ip], "conditions": {"ready": True}} for ip in sorted(addresses)])


def provision(args):
    fleet = args.fleet
    cli = ["kubectl", "--kubeconfig", args.kubeconfig, "--request-timeout=15s"]
    core = [*cli, "-n", args.core_namespace]
    dpf = [*cli, "-n", args.dpf_namespace]
    cm = get(core, "configmap", fleet)
    if cm["metadata"]["labels"].get("dante.nvidia.com/simulator-fleet") != fleet:
        raise ValueError("fleet route ownership mismatch")
    if "dpu-inventory.json" in cm["data"]:
        identities = json.loads(cm["data"]["dpu-inventory.json"])
    else:
        identities = json.loads(cm["data"]["routes.json"])["identities"]
    dpus = get(dpf, "dpus")
    bindings = {}
    objects = {}
    for ip, route in identities.items():
        if route["kind"] != "bluefield-dpu":
            continue
        serial = route["serial"]
        device = "device-" + route["mac"].lower().replace(":", "-")
        obj, = [d for d in dpus if d["spec"]["serialNumber"] == serial and d["spec"]["dpuDeviceName"] == device]
        hardware = get(dpf, "dpudevice", device)["spec"]
        if (hardware["bmcIp"] != ip or hardware["serialNumber"] != serial or
                obj["spec"]["cluster"]["name"] != args.cluster or
                obj["spec"]["cluster"]["namespace"] != args.dpf_namespace or serial in bindings):
            raise ValueError("DPF binding conflicts with simulation route")
        bfb = get(dpf, "bfb", obj["spec"]["bfb"])
        versions = bfb["status"]["versions"]
        if bfb["status"]["phase"] != "Ready" or not versions["uefi"] or not versions["bsp"]:
            raise ValueError("selected BFB lacks prepared bundle versions")
        objects[serial] = obj
        bindings[serial] = dict(Name=obj["metadata"]["name"], Device=device, Cluster=args.cluster,
                                BFB=obj["spec"]["bfb"], UEFI=versions["uefi"], BSP=versions["bsp"])
    if not bindings:
        raise ValueError("fleet has no DPF devices")
    existing = get(core, "secret", fleet+"-node-access")
    if existing and existing["metadata"].get("labels", {}).get(OWNER) != fleet:
        raise ValueError("foreign node access Secret")
    if existing and existing.get("data", {}).get("config.json"):
        previous = json.loads(base64.b64decode(existing["data"]["config.json"]))
        for serial, binding in bindings.items():
            old = previous["Devices"].get(serial, {})
            if old.get("stock_forge"):
                if not args.kubelet_managed or any(old.get(k) != binding[k] for k in ("Name", "Device", "Cluster")):
                    raise ValueError("stock Forge ownership conflicts with requested binding")
                binding["stock_forge"] = True
    registry = bfb_registry(dpf)
    names = [b["Name"] for b in bindings.values()]
    with tempfile.TemporaryDirectory() as tmp, tenant_access(dpf, args.cluster, Path(tmp)/"tenant") as (tenant, info):
        if args.kubelet_managed:
            prepare_worker_dns(core, tenant, fleet)
            roots = get(core, "secret", "nico-roots")
            bundle = base64.b64decode(roots["data"]["ca.crt"], validate=True).decode("ascii")
            if "PRIVATE KEY" in bundle:
                raise ValueError("site trust bundle contains private material")
            ssl.create_default_context(cadata=bundle)
            ensure([*tenant, "-n", args.dpf_namespace], "ConfigMap", fleet+"-bootstrap-ca", fleet,
                   data={"ca.crt": bundle})
        tenant += ["-n", "default"]
        verify_access_boundary(tenant, fleet, "default")
        def prepare_node(item):
            serial, binding = item
            ensure(tenant, "Node", binding["Name"], fleet, kubelet_managed=args.kubelet_managed, metadata={"annotations": {SERIAL: serial}},
                   spec={"unschedulable": not args.kubelet_managed, "taints": [{"key": OWNER, "value": fleet, "effect": "NoSchedule"}]})
        with ThreadPoolExecutor(max_workers=4) as pool:
            list(pool.map(prepare_node, bindings.items()))
        data = {"tenant.crt": base64.b64decode(info["certificate-authority-data"]).decode(),
                "tenant.token": access(tenant, names, fleet, "default", args.kubelet_managed),
                "config.json": json.dumps(dict(Fleet=fleet, Namespace=args.dpf_namespace, Registry=registry,
                                               Tenant=info["server"], Devices=bindings, KubeletManaged=args.kubelet_managed))}
        images = {}
        for serial, obj in objects.items():
            status = obj.get("status", {})
            bundle = status.get("bfbFile", "").removeprefix("/bfb/")
            cfg = status.get("bfCFGFile", "").removeprefix("/bfb/")
            meta = obj["metadata"]
            if (not meta.get("deletionTimestamp") and bundle == args.dpf_namespace+"-"+bindings[serial]["BFB"]+".bfb"
                    and cfg == "bfcfg/"+args.dpf_namespace+"_"+meta["name"]+"_"+meta["uid"]):
                uri = f"{registry}/bfb/??{bundle},{cfg}?/bfb-to-install"
                images[serial] = "dsx-image-"+hashlib.sha256((serial+"\n"+uri).encode()).hexdigest()
        ensure(core, "ConfigMap", fleet+"-node-images", fleet,
               data={"registry": registry, "namespace": args.dpf_namespace, "cluster": args.cluster,
                     "bundles.json": json.dumps({s: b["BFB"] for s, b in bindings.items()}),
                     "images.json": json.dumps(images, sort_keys=True, separators=(",", ":"))})
        ensure(core, "Secret", fleet+"-node-access", fleet, type="Opaque", stringData=data)
    print(f"Prepared {len(names)} isolated Nodes and access Secret {fleet}-node-access")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    for key in ["kubeconfig", "core-namespace", "dpf-namespace", "fleet", "cluster"]:
        parser.add_argument("--"+key, required=True)
    parser.add_argument("--kubelet-managed", action="store_true", help="Delegate tenant Node status to real per-device kubelets and revoke fleet status access")
    provision(parser.parse_args())
