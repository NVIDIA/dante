#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Serve NICo's certificate names on each modeled wire, forwarding other DNS."""
import json
from k8s_state import kube
import runtime_images


def resources(image, upstream):
    blocks = []
    for subnet in ["192.168.49","192.168.50"]:
        blocks.append(f""".:53 {{
    bind {subnet}.206
    errors
    hosts {{
        {subnet}.176 carbide-api.forge nico-api.forge nico-api.nico-system.svc.cluster.local carbide-api.forge-system.svc.cluster.local
        {subnet}.201 carbide-pxe.forge nico-pxe.forge carbide-static-pxe.forge nico-pxe.nico-system.svc.cluster.local
        fallthrough
    }}
    forward . {upstream}
}}
""")
    labels = {"app.kubernetes.io/name":"nico-local-dpf-dns"}
    config = {"apiVersion":"v1","kind":"ConfigMap","metadata":{"name":"nico-local-dpf-dns","namespace":"nico-system"},"data":{"Corefile":"\n".join(blocks)}}
    deployment = {"apiVersion":"apps/v1","kind":"Deployment","metadata":{"name":"nico-local-dpf-dns","namespace":"nico-system"},"spec":{
        "replicas":1,"strategy":{"type":"Recreate"},"selector":{"matchLabels":labels},"template":{
            "metadata":{"labels":labels,"annotations":{"k8s.v1.cni.cncf.io/networks":json.dumps([
                {"name":"vm-admin","interface":"admin","ips":["192.168.49.206/24"]},
                {"name":"vm-oob","interface":"oob","ips":["192.168.50.206/24"]}])}},
            "spec":{"containers":[{"name":"dns","image":image,"args":["-conf","/etc/coredns/Corefile"],
                "securityContext":{"allowPrivilegeEscalation":False,"capabilities":{"add":["NET_BIND_SERVICE"],"drop":["ALL"]}},
                "volumeMounts":[{"name":"config","mountPath":"/etc/coredns","readOnly":True}]}],
                "volumes":[{"name":"config","configMap":{"name":"nico-local-dpf-dns"}}]}}}}
    runtime_images.pod(deployment['spec']['template']['spec'])
    return {"apiVersion":"v1","kind":"List","items":[config,deployment]}


def configure_scout_api():
    # These DNS names resolve directly to the API pod, bypassing the Service's
    # 443-to-1079 mapping. PXE passes this URL to Scout as server_uri at boot.
    kube('patch', 'configmap', 'nico-pxe-env-config', '-n', 'nico-system',
         '--type=merge', '-p', json.dumps({
             'data': {'CARBIDE_API_URL': 'https://carbide-api.forge:1079'}}))
    # envFrom is captured when a Pod starts. Set the client-facing URL in the
    # template as well so an existing PXE process cannot retain the 443 default.
    kube('patch', 'deployment', 'nico-pxe', '-n', 'nico-system',
         '--type=strategic', '-p', json.dumps({'spec': {'template': {'spec': {
             'containers': [{'name': 'nico-pxe', 'env': [{
                 'name': 'CARBIDE_API_URL', 'value': 'https://carbide-api.forge:1079',
                 'valueFrom': None}]}]}}}}))
    kube('rollout', 'status', 'deployment/nico-pxe', '-n', 'nico-system', '--timeout=5m')


if __name__ == '__main__':
    configure_scout_api()
    dns = json.loads(kube('get','deployment','coredns','-n','kube-system','-o','json'))
    image = next(container['image'] for container in dns['spec']['template']['spec']['containers'] if container['name']=='coredns')
    if runtime_images.selection(image) != image:
        runtime_images.preflight('nico-system', kube)
    upstream = kube('get','service','kube-dns','-n','kube-system','-o','jsonpath={.spec.clusterIP}').strip()
    if not upstream or upstream=='None':
        raise ValueError('MicroK8s cluster DNS must be enabled')
    kube('apply','-f','-',input=json.dumps(resources(image,upstream)))
