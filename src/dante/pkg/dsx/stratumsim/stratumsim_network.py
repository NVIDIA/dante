# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Owned, single-node Multus transit for native simulator DHCP/PXE traffic."""
import hashlib
import ipaddress
import json
import re
import subprocess
import sys
import tomllib
import uuid

OWNER = {"app.kubernetes.io/managed-by": "DANTE"}
NAD = "dante-host-inband"
RECEIPT = "dante.nvidia.com/native-network"
LINK_LOCAL = ipaddress.ip_network("169.254.0.0/16")


def run(args, data=None):
    result = subprocess.run(args, input=data, text=True, capture_output=True)
    if result.returncode:
        raise RuntimeError("command failed: " + " ".join(args[:5]) + ": " + result.stderr[-2000:])
    return result.stdout


def kube(*args, data=None):
    return run(["microk8s", "kubectl", *args], data)


def get(kind, name=None, namespace=None):
    args = ["get", kind]
    if name:
        args.append(name)
    if namespace:
        args += ["-n", namespace]
    args += ["-o", "json", "--ignore-not-found"]
    value = kube(*args).strip()
    return json.loads(value) if value else None


def owned(obj):
    return obj and obj["metadata"].get("labels", {}).get("app.kubernetes.io/managed-by") == "DANTE"


def endpoint(service, node):
    obj = get("endpoints", service, "nico-system")
    addresses = {(a["ip"], a.get("nodeName")) for subset in (obj or {}).get("subsets", []) for a in subset.get("addresses", [])}
    if len(addresses) != 1:
        raise RuntimeError(service + " requires exactly one ready endpoint")
    address, endpoint_node = addresses.pop()
    if endpoint_node != node or not ipaddress.ip_address(address).version == 4:
        raise RuntimeError(service + " must be IPv4 on the simulator node")
    return address


def prepare(config):
    transit = ipaddress.ip_network(config["transit_cidr"])
    if transit.version != 4 or transit.prefixlen != 30 or not transit.subnet_of(LINK_LOCAL):
        raise RuntimeError("native transit requires a link-local IPv4 /30; global bridge addresses trigger MicroK8s certificate reissue and runtime restart")
    ns, service = config["namespace"], config["service"]
    namespace, deployment = get("namespace", ns), get("deployment", service, ns)
    if not owned(namespace) or not owned(deployment):
        raise RuntimeError("refusing unowned StratumSIM resources")
    # A globally numbered bridge is unsafe with Calico first-found: it can
    # become the node's advertised address. Never modify shared CNI settings.
    calico = get("daemonset", "calico-node", "kube-system")
    containers = (calico or {}).get("spec", {}).get("template", {}).get("spec", {}).get("containers", [])
    methods = [entry.get("value") for container in containers for entry in container.get("env", [])
               if entry["name"] == "IP_AUTODETECTION_METHOD"]
    if methods != ["kubernetes-internal-ip"]:
        raise RuntimeError("native numbered transit requires existing Calico kubernetes-internal-ip autodetection; refusing to change shared networking")
    nodes = get("nodes")["items"]
    if len(nodes) != 1:
        raise RuntimeError("native simulator transit currently requires a single-node lab")
    node = nodes[0]["metadata"]["name"]
    dhcp, pxe = endpoint("nico-dhcp", node), endpoint("nico-pxe", node)
    host = ipaddress.ip_network(config["cidr"])
    bridge = "dss" + hashlib.sha256(ns.encode()).hexdigest()[:8]
    gateway, pod_ip = str(transit[1]), str(transit[2])
    receipt = {"cidr": str(host), "transit_cidr": str(transit), "bridge": bridge, "via": pod_ip, "protocol": "186"}
    existing = get("network-attachment-definition", NAD, ns)
    if existing and (not owned(existing) or existing["metadata"].get("annotations", {}).get(RECEIPT) != json.dumps(receipt, sort_keys=True)):
        raise RuntimeError("existing native network attachment is foreign or has different addressing")
    routes = json.loads(run(["ip", "-N", "-j", "-4", "route", "show", "table", "main"]))
    route_present = False
    for route in routes:
        destination = route.get("dst", "default")
        if destination == "default":
            continue
        network = ipaddress.ip_network(destination, strict=False)
        if host.overlaps(network):
            if existing and destination == str(host) and route.get("gateway") == pod_ip and route.get("dev") == bridge and str(route.get("protocol")) == "186":
                route_present = True
            else:
                raise RuntimeError("native host range overlaps an existing host route")
        # Linux may have an automatic connected link-local /16 on a physical
        # NIC. Only that aggregate is allowed; specific allocations still fail.
        link_local_aggregate = network == LINK_LOCAL and str(route.get("scope")) == "253" and str(route.get("protocol")) == "2" and not route.get("gateway")
        if transit.overlaps(network) and not link_local_aggregate and not (existing and destination == str(transit) and route.get("dev") == bridge):
            raise RuntimeError("native transit overlaps an existing host route")
    addresses = json.loads(run(["ip", "-j", "-4", "addr", "show"]))
    for interface in addresses:
        for address in interface.get("addr_info", []):
            local = ipaddress.ip_address(address["local"])
            if local in transit and not (existing and interface["ifname"] == bridge and str(local) == gateway):
                raise RuntimeError("native transit overlaps an existing interface address")
    links = json.loads(run(["ip", "-j", "link", "show"]))
    if not existing and any(link["ifname"] == bridge for link in links):
        raise RuntimeError("refusing an existing unowned bridge")
    cni = {"cniVersion": "0.3.1", "type": "bridge", "bridge": bridge, "isGateway": True, "isDefaultGateway": False, "ipMasq": False,
           "ipam": {"type": "static", "addresses": [{"address": pod_ip + "/30"}],
                    "routes": [{"dst": ip + "/32", "gw": gateway} for ip in sorted({dhcp, pxe})]}}
    attachment = {"apiVersion": "k8s.cni.cncf.io/v1", "kind": "NetworkAttachmentDefinition",
                  "metadata": {"name": NAD, "namespace": ns, "labels": OWNER, "annotations": {RECEIPT: json.dumps(receipt, sort_keys=True)}},
                  "spec": {"config": json.dumps(cni, sort_keys=True)}}
    template = deployment["spec"]["template"]
    annotations = template["metadata"].get("annotations", {})
    network_annotation = json.dumps([{"name": NAD, "interface": "nico-sim"}])
    if annotations.get("k8s.v1.cni.cncf.io/networks", network_annotation) != network_annotation:
        raise RuntimeError("refusing to replace other secondary network attachments")
    containers = template["spec"]["containers"]
    sims = [c for c in containers if c["name"] == "stratumsim"]
    if len(sims) != 1 or deployment["spec"].get("replicas", 1) != 1:
        raise RuntimeError("native network requires exactly one simulator")
    security = sims[0].get("securityContext", {})
    if security.get("privileged") or security.get("allowPrivilegeEscalation"):
        raise RuntimeError("unexpected privileged simulator configuration")
    # This runtime loses effective capabilities when executing the non-root
    # image entrypoint. Root with only these two capabilities lets the native
    # backend install AnyIP routes, strictly inside this pod's network namespace.
    security = dict(security, runAsUser=0, runAsNonRoot=False,
                    capabilities={"drop": ["ALL"], "add": ["NET_ADMIN", "NET_BIND_SERVICE"]})
    proxies = [c for c in containers if c["name"] == "bmc-identity-proxy"]
    dataset_configmap = None
    if config.get("dataset_sha256"):
        sha = config["dataset_sha256"]
        router = get("deployment", "stratumsim-dataset-router", ns)
        if (not owned(router) or not re.fullmatch(r"[0-9a-f]{64}", sha)
                or deployment["metadata"].get("annotations", {}).get("dante.nvidia.com/dataset-sha256") != sha
                or router["metadata"].get("annotations", {}).get("dante.nvidia.com/dataset-sha256") != sha):
            raise RuntimeError("dataset DHCP requires matching owned simulator and router")
        router_containers = router["spec"]["template"]["spec"]["containers"]
        if len(router_containers) != 1 or router_containers[0]["name"] != "stratumsim-dataset-router":
            raise RuntimeError("unexpected dataset router image owner")
        proxies = router_containers
        macs = config.get("host_macs", [])
        if (not macs or len(macs) != len(set(m.lower() for m in macs))
                or any(not re.fullmatch(r"02(?::[0-9a-fA-F]{2}){5}", m) for m in macs)):
            raise RuntimeError("dataset DHCP requires distinct modeled host MACs")
        volumes = [v for v in template["spec"]["volumes"] if v["name"] == "config" and "configMap" in v]
        if len(volumes) != 1 or not config.get("dhcp_proxy_script"):
            raise RuntimeError("dataset DHCP requires the simulator config volume and adapter source")
        dataset_configmap = get("configmap", volumes[0]["configMap"]["name"], ns)
        if not owned(dataset_configmap):
            raise RuntimeError("refusing foreign dataset DHCP config")
    if len(proxies) != 1 or config["gateway"] != str(host[1]):
        raise RuntimeError("DHCP compatibility requires the owned proxy image and first host address gateway")
    dhcp_proxy = {"name": "dhcp-compatibility-proxy", "image": proxies[0]["image"], "imagePullPolicy": "IfNotPresent",
                  "command": ["python3", "/etc/stratumsim/dhcp-proxy.py", "--server", dhcp,
                              "--gateway", config["gateway"], "--relay", str(host[2])],
                  "securityContext": {"runAsUser": 0, "runAsNonRoot": False, "allowPrivilegeEscalation": False,
                                      "capabilities": {"drop": ["ALL"], "add": ["NET_BIND_SERVICE"]}},
                  "volumeMounts": [{"name": "config", "mountPath": "/etc/stratumsim", "readOnly": True}]}
    if dataset_configmap:
        for mac in config["host_macs"]:
            dhcp_proxy["command"] += ["--mac", mac]
    annotation_patch = {"k8s.v1.cni.cncf.io/networks": network_annotation,
                        "dante.nvidia.com/native-network-sha": hashlib.sha256(json.dumps(cni, sort_keys=True).encode()).hexdigest()}
    if dataset_configmap:
        source = config["dhcp_proxy_script"]
        annotation_patch["dante.nvidia.com/dhcp-proxy-sha"] = hashlib.sha256(source.encode()).hexdigest()
        kube("patch", "configmap", dataset_configmap["metadata"]["name"], "-n", ns, "--type=merge", "-p",
             json.dumps({"metadata": {"resourceVersion": dataset_configmap["metadata"]["resourceVersion"]},
                         "data": {"dhcp-proxy.py": source}}))
    kube("apply", "-f", "-", data=json.dumps(attachment))
    patch = {"metadata": {"resourceVersion": deployment["metadata"]["resourceVersion"]},
             "spec": {"strategy": {"type": "Recreate", "rollingUpdate": None},
                      "template": {"metadata": {"annotations": annotation_patch},
                                   "spec": {"containers": [{"name": "stratumsim", "securityContext": security}, dhcp_proxy]}}}}
    kube("patch", "deployment", service, "-n", ns, "--type=strategic", "-p", json.dumps(patch))
    kube("rollout", "status", "deployment/" + service, "-n", ns, "--timeout=120s")
    if not route_present:
        run(["sudo", "-n", "ip", "route", "add", str(host), "via", pod_ip, "dev", bridge, "proto", "186"])
    return {"dhcp": dhcp, "pxe": pxe}


def destroy(config):
    ns = config["namespace"]
    namespace = get("namespace", ns)
    if not namespace:
        return {"removed": False}
    if not owned(namespace):
        raise RuntimeError("refusing to destroy an unowned namespace")
    # Dataset routing may also preserve an independently deployed single-host
    # simulator. Never delete the active shared proxy as a namespace side effect.
    router = get("deployment", "stratumsim-dataset-router", ns)
    if router:
        api_config = get("configmap", "nico-api-config-files", "nico-system")
        for name, source in (api_config or {}).get("data", {}).items():
            if name in ("nico-api-config.toml", "carbide-api-config.toml"):
                proxy = tomllib.loads(source).get("site_explorer", {}).get("bmc_proxy")
                if proxy == "stratumsim-dataset-router." + ns + ".svc.cluster.local:443":
                    raise RuntimeError("detach the active NICo dataset BMC proxy before destroying its namespace; preserved simulator routes would otherwise break")
    resources = kube("api-resources", "--api-group=k8s.cni.cncf.io", "-o", "name")
    attachment = get("network-attachment-definition", NAD, ns) if "network-attachment-definitions" in resources else None
    receipt = None
    if attachment:
        if not owned(attachment):
            raise RuntimeError("refusing foreign native network attachment")
        receipt = json.loads(attachment["metadata"]["annotations"][RECEIPT])
        expected_bridge = "dss" + hashlib.sha256(ns.encode()).hexdigest()[:8]
        if receipt["bridge"] != expected_bridge or receipt["protocol"] != "186":
            raise RuntimeError("invalid native network ownership receipt")
        host = ipaddress.ip_network(receipt["cidr"])
        transit = ipaddress.ip_network(receipt["transit_cidr"])
        if host.version != 4 or not 20 <= host.prefixlen <= 28 or transit.prefixlen != 30 or receipt["via"] != str(transit[2]):
            raise RuntimeError("invalid native network cleanup addresses")
        routes = json.loads(run(["ip", "-N", "-j", "-4", "route", "show", str(host)]))
        for route in routes:
            if route.get("dst") != str(host) or route.get("gateway") != receipt["via"] or route.get("dev") != expected_bridge or str(route.get("protocol")) != "186":
                raise RuntimeError("refusing modified native network route")
    kube("delete", "namespace", ns, "--wait=true", "--timeout=" + str(config["timeout"]) + "s")
    if receipt:
        routes = json.loads(run(["ip", "-N", "-j", "-4", "route", "show", receipt["cidr"]]))
        if routes:
            run(["sudo", "-n", "ip", "route", "del", receipt["cidr"], "via", receipt["via"], "dev", receipt["bridge"], "proto", "186"])
        links = json.loads(run(["ip", "-j", "link", "show"]))
        if any(link.get("master") == receipt["bridge"] for link in links):
            raise RuntimeError("owned bridge still has attached interfaces; retained")
        if any(link["ifname"] == receipt["bridge"] for link in links):
            run(["sudo", "-n", "ip", "link", "delete", "dev", receipt["bridge"], "type", "bridge"])
    return {"removed": True}


def restart_relay(config):
    ns, service = config["namespace"], config["service"]
    namespace, deployment = get("namespace", ns), get("deployment", service, ns)
    attachment = get("network-attachment-definition", NAD, ns)
    if not owned(namespace) or not owned(deployment) or not owned(attachment):
        raise RuntimeError("refusing relay restart for unowned StratumSIM resources")
    receipt = json.loads(attachment["metadata"].get("annotations", {}).get(RECEIPT, "{}"))
    if receipt.get("bridge") != "dss" + hashlib.sha256(ns.encode()).hexdigest()[:8] or receipt.get("protocol") != "186":
        raise RuntimeError("refusing relay restart without native ownership receipt")
    template = deployment["spec"]["template"]
    networks = json.loads(template["metadata"].get("annotations", {}).get("k8s.v1.cni.cncf.io/networks", "[]"))
    if networks != [{"name": NAD, "interface": "nico-sim"}] or deployment["spec"].get("replicas", 1) != 1:
        raise RuntimeError("refusing relay restart with foreign attachment or replica count")
    if sum(c["name"] == "stratumsim" for c in template["spec"]["containers"]) != 1:
        raise RuntimeError("relay restart requires exactly one StratumSIM container")
    patch = {"metadata": {"resourceVersion": deployment["metadata"]["resourceVersion"]},
             "spec": {"template": {"metadata": {"annotations": {
                 "dante.nvidia.com/relay-recovery": str(uuid.uuid4())}}}}}
    kube("patch", "deployment", service, "-n", ns, "--type=merge", "-p", json.dumps(patch))
    kube("rollout", "status", "deployment/" + service, "-n", ns, "--timeout=120s")
    return {"restarted": True}


if __name__ == "__main__":
    try:
        config = json.loads(sys.argv[1])
        actions = {"destroy": destroy, "restart-relay": restart_relay, "prepare": prepare}
        result = actions[config.get("action", "prepare")](config)
        if config.get("action") == "destroy":
            print("DANTE_STRATUMSIM_REMOVED=" + str(result["removed"]).lower())
        else:
            print(json.dumps(result))
    except (RuntimeError, ValueError, KeyError) as error:
        print(str(error), file=sys.stderr)
        sys.exit(1)
