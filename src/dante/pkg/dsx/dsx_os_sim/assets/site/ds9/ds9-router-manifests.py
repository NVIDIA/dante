#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""ds9-router-manifests.py apply DIR RUN: the data hall objects of the DS9 BMC router, as a JSON v1 List.

DANTE's StratumSim dataset router: an in-cluster Deployment + Service that NICo's BMC_PROXY points at, running
ds9-bmc-router.py with the simulator's routes. The List: Namespace ds9-bmc, ConfigMap ds9-bmc-router (router.py,
routes.json), Secret ds9-bmc-router-tls, Deployment and Service ds9-bmc-router (:443). (RMS reaches the addresses
directly, through the simulator's bridge: ds9-up.sh bridge.)
DIR has ds9-bmc-router.py; RUN has routes.json, router.pem and router.key (ds9-up.sh routes).
DS9_ROUTER_IMAGE: a Python 3 image (default docker.io/alpine/k8s:1.34.1, which the data
hall cluster already runs). DS9_ROUTER_REPLICAS (default 2) and DS9_ROUTER_WORKERS (processes each, default 4)."""
import pathlib
import base64, hashlib, json, os, sys

mode, directory, run = sys.argv[1:4]
image = os.environ.get("DS9_ROUTER_IMAGE", "docker.io/alpine/k8s:1.34.1")
router = pathlib.Path(f"{directory}/ds9-bmc-router.py").read_text()
routes = pathlib.Path(f"{run}/routes.json").read_text()
digest = hashlib.sha256((router + routes).encode()).hexdigest()[:16]
labels = {"app": "ds9-bmc-router", "app.kubernetes.io/managed-by": "dsx-site-ds9"}
b64 = lambda path: base64.b64encode(pathlib.Path(path).read_bytes()).decode()
mounts = [{"name": "ds9-bmc", "mountPath": "/etc/ds9", "readOnly": True},
          {"name": "ds9-bmc-tls", "mountPath": "/etc/ds9-tls", "readOnly": True}]
volumes = [{"name": "ds9-bmc", "configMap": {"name": "ds9-bmc-router"}},
           {"name": "ds9-bmc-tls", "secret": {"secretName": "ds9-bmc-router-tls"}}]
serve = ["python3", "/etc/ds9/router.py", "--routes", "/etc/ds9/routes.json",
         "--certificate", "/etc/ds9-tls/tls.crt", "--key", "/etc/ds9-tls/tls.key"]


def config(namespace):
    meta = lambda name: {"name": name, "namespace": namespace, "labels": labels}
    return [{"apiVersion": "v1", "kind": "ConfigMap", "metadata": meta("ds9-bmc-router"),
             "data": {"router.py": router, "routes.json": routes}},
            {"apiVersion": "v1", "kind": "Secret", "metadata": meta("ds9-bmc-router-tls"), "type": "kubernetes.io/tls",
             "data": {"tls.crt": b64(f"{run}/router.pem"), "tls.key": b64(f"{run}/router.key")}}]


if mode == "apply":
    meta = {"name": "ds9-bmc-router", "namespace": "ds9-bmc", "labels": labels}
    container = {"name": "router", "image": image, "imagePullPolicy": "IfNotPresent", "command": serve + ["--port", "10443"],
                 "env": [{"name": "DS9_ROUTER_WORKERS", "value": os.environ.get("DS9_ROUTER_WORKERS", "4")}],
                 "ports": [{"name": "redfish", "containerPort": 10443}],
                 "readinessProbe": {"tcpSocket": {"port": "redfish"}, "periodSeconds": 5},
                 "securityContext": {"runAsUser": 10001, "runAsNonRoot": True, "allowPrivilegeEscalation": False,
                                     "capabilities": {"drop": ["ALL"]}},
                 "resources": {"requests": {"cpu": "500m", "memory": "256Mi"}, "limits": {"cpu": "4", "memory": "2Gi"}},
                 "volumeMounts": mounts}
    items = [{"apiVersion": "v1", "kind": "Namespace", "metadata": {"name": "ds9-bmc", "labels": labels}},
             *config("ds9-bmc"),
             {"apiVersion": "apps/v1", "kind": "Deployment", "metadata": meta,
              "spec": {"replicas": int(os.environ.get("DS9_ROUTER_REPLICAS", "2")),
                       "selector": {"matchLabels": {"app": "ds9-bmc-router"}},
                       "template": {"metadata": {"labels": labels, "annotations": {"ds9.dsx-site/config": digest}},
                                    "spec": {"automountServiceAccountToken": False, "containers": [container],
                                             "volumes": volumes}}}},
             {"apiVersion": "v1", "kind": "Service", "metadata": meta,
              "spec": {"selector": {"app": "ds9-bmc-router"},
                       "ports": [{"name": "redfish", "port": 443, "targetPort": "redfish"}]}}]
    print(json.dumps({"apiVersion": "v1", "kind": "List", "items": items}))
else:
    sys.exit("usage: ds9-router-manifests.py apply DIR RUN")
