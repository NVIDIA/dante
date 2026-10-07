#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Record and restore only fields changed by the DPF attachment adapter."""
import json
import os
from pathlib import Path
import subprocess
import sys

RESOURCES = [
    ("nico-system",kind,name)
    for kind,names in {
        "deployment":["nico-api","nico-pxe","nico-dhcp","nico-bmc-proxy","nico-local-dhcp-relay","nico-local-dpf-dns"],
        "configmap":["nico-api-config-files","nico-api-site-config-files","nico-pxe-env-config","nico-dhcp-config","nico-local-dhcp-relay","nico-local-pxe-autoexec","nico-local-dpf-dns"],
        "service":["nico-pxe-external","nico-pxe-external-80","nico-local-dpf-dns"],
        "network-attachment-definition":["vm-bmc-admin","vm-admin","vm-oob","vm-fabric"],
    }.items() for name in names
] + [("metallb-system", kind, "dante-nico-tor") for kind in ("bgppeer", "bgpadvertisement")] + [("nico-rest","deployment","nico-rest-api")] + [
    ("dpf-operator-system",kind,name) for kind,name in [
        ("service","nico-local-dpf-bfb-registry"), ("secret","nico-local-site-root"),
        ("secret","nico-local-oci-helm"), ("configmap","nico-local-dpf-registry-ca"),
        ("deployment","dpuservice-controller-manager"), ("dpfoperatorconfig","dpfoperatorconfig"),
    ]
]
CREATED = {"dante-nico-tor","nico-local-dhcp-relay","nico-local-pxe-autoexec","nico-local-dpf-dns","vm-bmc-admin","vm-admin","vm-oob","vm-fabric","nico-local-dpf-bfb-registry","nico-local-site-root","nico-local-oci-helm","nico-local-dpf-registry-ca"}


def kube(*args, input=None):
    return subprocess.run([os.environ["KUBECTL_BIN"],"--kubeconfig",os.environ["KUBECONFIG"],*args],input=input,text=True,capture_output=True,check=True).stdout


def get(namespace,kind,name):
    # CRDs can disappear after the prerequisites release is removed.
    if not kube("get","namespace",namespace,"--ignore-not-found","-o","name").strip():
        return None
    try:
        data = kube("get",kind,name,"-n",namespace,"--ignore-not-found","-o","json")
    except subprocess.CalledProcessError as error:
        if "the server doesn't have a resource type" in error.stderr:
            return None
        raise
    return json.loads(data) if data.strip() else None


def projection(resource):
    if resource is None:
        return None
    result = {key:resource[key] for key in ["spec","data","type"] if key in resource}
    annotations = resource.get("metadata",{}).get("annotations",{})
    result["metadata"] = {"annotations":{key:value for key,value in annotations.items() if key in ["k8s.v1.cni.cncf.io/networks","metallb.universe.tf/loadBalancerIPs"]}}
    return result


MISSING = object()


def changes(before, after, prefix=""):
    if before == after:
        return []
    if isinstance(before,dict) and isinstance(after,dict):
        result = []
        for key in sorted(before.keys() | after.keys()):
            escaped = key.replace("~","~0").replace("/","~1")
            result.extend(changes(before.get(key,MISSING),after.get(key,MISSING),prefix+"/"+escaped))
        return result
    return [(prefix,before,after)]


def at(resource,path):
    value = resource
    for key in path.lstrip('/').split('/'):
        key = key.replace('~1','/').replace('~0','~')
        if not isinstance(value,dict) or key not in value:
            return MISSING
        value = value[key]
    return value


def restore(before,after,current):
    if current is None:
        return []
    if current["metadata"]["uid"] != after["metadata"]["uid"]:
        raise ValueError("refusing to restore a recreated Kubernetes resource")
    patch = [{"op":"test","path":"/metadata/resourceVersion","value":current["metadata"]["resourceVersion"]}]
    for path,original,applied in changes(projection(before),projection(after)):
        actual = at(projection(current),path)
        if actual == original:
            continue
        if actual != applied:
            raise ValueError("Kubernetes field changed after DPF attachment: "+path)
        if original is MISSING:
            patch.append({"op":"remove","path":path})
        else:
            patch.append({"op":"add" if applied is MISSING else "replace","path":path,"value":original})
    return patch if len(patch)>1 else []


def main(runtime,mode):
    baseline_path = runtime/"backups/kubernetes-before.json"
    applied_path = runtime/"backups/kubernetes-after.json"
    if mode == "before" and baseline_path.exists():
        if not applied_path.exists():
            raise ValueError("no applied snapshot is available; inspect the interrupted DPF attachment before retrying")
        for key,applied in json.loads(applied_path.read_text()).items():
            current = get(*key.split('/'))
            if projection(current) != projection(applied) or (current is not None and current["metadata"]["uid"] != applied["metadata"]["uid"]):
                raise ValueError("Kubernetes resource changed since the interrupted DPF attachment: "+key)
        return
    if mode in ["before","after"]:
        objects = {"/".join(ref):get(*ref) for ref in RESOURCES}
        if mode == "before":
            for ref,resource in objects.items():
                if resource is not None and ref.split('/')[-1] in CREATED:
                    raise ValueError("refusing pre-existing unowned DPF attachment resource: "+ref)
        destination = baseline_path if mode == "before" else applied_path
        temporary = destination.with_suffix(".tmp")
        temporary.write_text(json.dumps(objects))
        temporary.chmod(0o600)
        temporary.replace(destination)
    elif mode == "restore":
        if not baseline_path.exists():
            return
        if not applied_path.exists():
            raise ValueError("no applied Kubernetes snapshot is available for safe restoration")
        before,after = json.loads(baseline_path.read_text()),json.loads(applied_path.read_text())
        for key,baseline in before.items():
            namespace,kind,name = key.split('/')
            applied = after.get(key)
            if applied is None:
                continue
            current = get(namespace,kind,name)
            if current is None:
                continue
            if baseline is None:
                if current["metadata"]["uid"] != applied["metadata"]["uid"]:
                    raise ValueError("refusing to remove a recreated DPF attachment resource: "+key)
                kube("delete",kind,name,"-n",namespace,"--wait=true")
            else:
                patch = restore(baseline,applied,current)
                if patch:
                    kube("patch",kind,name,"-n",namespace,"--type=json","-p",json.dumps(patch))
    else:
        raise ValueError("unknown snapshot operation")


if __name__ == '__main__':
    main(Path(sys.argv[1]),sys.argv[2])
