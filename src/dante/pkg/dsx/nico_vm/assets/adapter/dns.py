#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Serve NICo's certificate names on each modeled wire, forwarding other DNS."""
import hashlib
import ipaddress
import json
import os
from pathlib import Path
import subprocess
import time
from k8s_state import kube


def resources(image, upstream, pxe_address, api_address):
    api_address = str(ipaddress.IPv4Address(api_address))
    pxe_address = str(ipaddress.IPv4Address(pxe_address))
    blocks = []
    for subnet in ["192.168.50"]:
        blocks.append(f""".:53 {{
    bind {subnet}.206
    errors
    hosts {{
        {api_address} nico-api.nico-system
        {subnet}.176 carbide-api.forge nico-api.forge nico-api.nico-system.svc.cluster.local carbide-api.forge-system.svc.cluster.local
        {pxe_address} carbide-pxe.forge nico-pxe.forge carbide-static-pxe.forge nico-pxe.nico-system.svc.cluster.local
        fallthrough
    }}
    forward . {upstream}
}}
""")
    blocks.append(f""".:1053 {{
    errors
    hosts {{
        {api_address} nico-api.nico-system
        192.168.50.176 carbide-api.forge nico-api.forge nico-api.nico-system.svc.cluster.local carbide-api.forge-system.svc.cluster.local
        {pxe_address} carbide-pxe.forge nico-pxe.forge carbide-static-pxe.forge nico-pxe.nico-system.svc.cluster.local
        fallthrough
    }}
    forward . {upstream}
}}
""")
    labels = {"app.kubernetes.io/name":"nico-local-dpf-dns"}
    config = {"apiVersion":"v1","kind":"ConfigMap","metadata":{"name":"nico-local-dpf-dns","namespace":"nico-system"},"data":{"Corefile":"\n".join(blocks)}}
    deployment = {"apiVersion":"apps/v1","kind":"Deployment","metadata":{"name":"nico-local-dpf-dns","namespace":"nico-system"},"spec":{
        "replicas":1,"strategy":{"type":"Recreate"},"selector":{"matchLabels":labels},"template":{
            "metadata":{"labels":labels,"annotations":{"dante.nvidia.com/dns-config-sha256":hashlib.sha256(config["data"]["Corefile"].encode()).hexdigest(),"k8s.v1.cni.cncf.io/networks":json.dumps([
                {"name":"vm-oob","interface":"oob","ips":["192.168.50.206/24"]}])}},
            "spec":{"containers":[{"name":"dns","image":image,"args":["-conf","/etc/coredns/Corefile"],
                "securityContext":{"allowPrivilegeEscalation":False,"capabilities":{"add":["NET_BIND_SERVICE"],"drop":["ALL"]}},
                "volumeMounts":[{"name":"config","mountPath":"/etc/coredns","readOnly":True}]}],
                "volumes":[{"name":"config","configMap":{"name":"nico-local-dpf-dns"}}]}}}}
    service = {"apiVersion": "v1", "kind": "Service", "metadata": {
        "name": "nico-local-dpf-dns", "namespace": "nico-system",
        "annotations": {}}, "spec": {
        "type": "LoadBalancer", "externalTrafficPolicy": "Local", "selector": labels,
        "ports": [{"name": "dns-" + protocol.lower(), "port": 53, "targetPort": 1053,
                   "protocol": protocol} for protocol in ("UDP", "TCP")]}}
    return {"apiVersion":"v1","kind":"List","items":[config,deployment,service]}


def own_resolver_service():
    name = 'nico-local-dpf-dns'
    deployment = json.loads(kube('get', 'deployment', name, '-n', 'nico-system', '-o', 'json'))
    service = json.loads(kube('get', 'service', name, '-n', 'nico-system', '-o', 'json'))
    owner = {'apiVersion': 'apps/v1', 'kind': 'Deployment', 'name': name,
             'uid': deployment['metadata']['uid']}
    existing = service['metadata'].get('ownerReferences', [])
    if any(item.get('uid') != owner['uid'] or item.get('kind') != owner['kind'] for item in existing):
        raise ValueError('modeled DNS service has an unrelated owner')
    if not existing:
        kube('patch', 'service', name, '-n', 'nico-system', '--type=merge', '-p',
             json.dumps({'metadata': {'ownerReferences': [owner]}}))


def routed_resolver():
    for attempt in range(60):
        service = json.loads(kube('get', 'service', 'nico-local-dpf-dns', '-n', 'nico-system', '-o', 'json'))
        addresses = service.get('status', {}).get('loadBalancer', {}).get('ingress', [])
        if len(addresses) == 1 and addresses[0].get('ip'):
            return str(ipaddress.IPv4Address(addresses[0]['ip']))
        time.sleep(1)
    raise ValueError('modeled routed DNS service did not receive a LoadBalancer address')


def configure_dhcp_resolver(address):
    resource = json.loads(kube('get', 'configmap', 'nico-dhcp-config', '-n', 'nico-system', '-o', 'json'))
    config = json.loads(resource['data']['kea_config.json'])
    found = False
    for hook in config['Dhcp4']['hooks-libraries']:
        parameters = hook.get('parameters', {})
        for key in ('nico-nameservers', 'carbide-nameservers'):
            if key in parameters:
                parameters[key] = address
                found = True
    if not found:
        raise ValueError('NICo DHCP nameserver hook configuration is missing')
    rendered = json.dumps(config, separators=(',', ':'))
    kube('patch', 'configmap', 'nico-dhcp-config', '-n', 'nico-system', '--type=merge', '-p',
         json.dumps({'data': {'kea_config.json': rendered}}))
    annotation = 'dante.nvidia.com/resolver'
    kube('patch', 'deployment', 'nico-dhcp', '-n', 'nico-system', '--type=merge', '-p',
         json.dumps({'spec': {'template': {'metadata': {'annotations': {annotation: address}}}}}))
    kube('rollout', 'status', 'deployment/nico-dhcp', '-n', 'nico-system', '--timeout=5m')
    applied_path = Path(os.environ['DANTE_DPF_RUNTIME']) / 'backups/kubernetes-after.json'
    if applied_path.exists():
        applied = json.loads(applied_path.read_text())
        applied['nico-system/configmap/nico-dhcp-config']['data']['kea_config.json'] = rendered
        applied['nico-system/deployment/nico-dhcp']['spec']['template']['metadata'].setdefault('annotations', {})[annotation] = address
        applied_path.write_text(json.dumps(applied))


def reconcile_agent_dns(corefile, resolver=None):
    # Agents resolve PXE once at startup. Roll only the modeled agent services
    # when the DNS configuration changes, retaining their controller owners.
    dpus = json.loads(kube('get', 'dpus', '-n', 'dpf-operator-system', '-o', 'json'))['items']
    if not dpus:
        return
    expected = {f'device-02-00-00-0{n}-00-01' for n in range(1, 4)}
    if any(dpu['spec']['dpuDeviceName'] not in expected for dpu in dpus):
        raise ValueError('refusing DNS reconciliation for unrelated DPUs')
    if resolver is not None:
        for number in range(1, 4):
            command = [os.environ['VM_BIN'], '--state-dir', os.environ['VM_STATE_DIR'],
                       'shell', f'nico-local-dpf-dpu-{number}', '--', 'sudo', '-n', 'sh', '-ec']
            # Refresh the active link as well as DHCP: an old unicast lease may
            # not immediately pick up the new server configuration.
            script = f"""if ! grep -qx 'nameserver {resolver}' /etc/resolv.conf; then
  networkctl renew oob_net0
  resolvectl dns oob_net0 {resolver}
  for attempt in $(seq 1 30); do
    grep -qx 'nameserver {resolver}' /etc/resolv.conf && exit 0
    sleep 1
  done
  echo 'DPU DHCP renewal did not install the routed resolver' >&2
  exit 1
fi"""
            subprocess.run(command + [script], text=True, capture_output=True, check=True, timeout=90)
    command = [str(Path(os.environ['DANTE_DPF_SOURCE']) / 'examples/nico-local-dpf/guest-dpu-kubectl.sh')]
    def tenant(*args):
        return subprocess.run(command + list(args), text=True, capture_output=True, check=True).stdout
    digest = hashlib.sha256((corefile + str(resolver)).encode()).hexdigest()
    key = 'dante.nvidia.com/dns-config-sha256'
    daemonsets = json.loads(tenant('get', 'daemonsets', '-A', '-o', 'json'))['items']
    for daemonset in daemonsets:
        template = daemonset['spec']['template']
        if not any(c['name'] in ('nico-dpu-agent', 'forge-dpu-agent') for c in template['spec']['containers']):
            continue
        if template.get('metadata', {}).get('annotations', {}).get(key) == digest:
            continue
        tenant('patch', 'daemonset', daemonset['metadata']['name'], '-n', daemonset['metadata']['namespace'],
               '--type=merge', '-p', json.dumps({'spec': {'template': {'metadata': {'annotations': {key: digest}}}}}))


def configure_scout_api():
    # Scout runs behind the DPU and must use the routed service, not OOB.
    # This name is present in the API certificate's subject alternative names.
    kube('patch', 'configmap', 'nico-pxe-env-config', '-n', 'nico-system',
         '--type=merge', '-p', json.dumps({
             'data': {'CARBIDE_API_URL': 'https://nico-api.nico-system:443'}}))


if __name__ == '__main__':
    configure_scout_api()
    dns = json.loads(kube('get','deployment','coredns','-n','kube-system','-o','json'))
    image = next(container['image'] for container in dns['spec']['template']['spec']['containers'] if container['name']=='coredns')
    upstream = kube('get','service','kube-dns','-n','kube-system','-o','jsonpath={.spec.clusterIP}').strip()
    if not upstream or upstream=='None':
        raise ValueError('MicroK8s cluster DNS must be enabled')
    service = json.loads(kube('get', 'service', 'nico-pxe-external-80', '-n', 'nico-system', '-o', 'json'))
    addresses = service.get('status', {}).get('loadBalancer', {}).get('ingress', [])
    if len(addresses) != 1 or not addresses[0].get('ip'):
        raise ValueError('PXE requires one routed LoadBalancer IPv4 address')
    api_service = json.loads(kube('get', 'service', 'nico-api-external', '-n', 'nico-system', '-o', 'json'))
    api_addresses = api_service.get('status', {}).get('loadBalancer', {}).get('ingress', [])
    if len(api_addresses) != 1 or not api_addresses[0].get('ip'):
        raise ValueError('Scout requires one routed API LoadBalancer IPv4 address')
    manifest = resources(image,upstream,addresses[0]['ip'],api_addresses[0]['ip'])
    kube('apply','-f','-',input=json.dumps(manifest))
    kube('rollout', 'status', 'deployment/nico-local-dpf-dns', '-n', 'nico-system', '--timeout=3m')
    kube('patch', 'deployment', 'nico-pxe', '-n', 'nico-system', '--type=merge', '-p',
         json.dumps({'spec': {'template': {'metadata': {'annotations': {
             'dante.nvidia.com/scout-api-url': 'https://nico-api.nico-system:443'}}}}}))
    kube('rollout', 'status', 'deployment/nico-pxe', '-n', 'nico-system', '--timeout=5m')
    applied_path = Path(os.environ['DANTE_DPF_RUNTIME']) / 'backups/kubernetes-after.json'
    if applied_path.exists():
        applied = json.loads(applied_path.read_text())
        applied['nico-system/configmap/nico-pxe-env-config']['data']['CARBIDE_API_URL'] = 'https://nico-api.nico-system:443'
        applied['nico-system/deployment/nico-pxe']['spec']['template']['metadata'].setdefault('annotations', {})['dante.nvidia.com/scout-api-url'] = 'https://nico-api.nico-system:443'
        applied_path.write_text(json.dumps(applied))
    own_resolver_service()
    resolver = routed_resolver()
    configure_dhcp_resolver(resolver)
    reconcile_agent_dns(manifest['items'][0]['data']['Corefile'], resolver)
