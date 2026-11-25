#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Serve NICo's certificate names on each modeled wire, forwarding other DNS."""
import hashlib
import ipaddress
import json
import os
from pathlib import Path
import re
import subprocess
import time
from k8s_state import kube


def routed_ntp_servers(services):
    addresses = set()
    for service in services['items']:
        if not re.fullmatch(r'nico-ntp-external-\d+', service['metadata']['name']):
            continue
        ingress = service.get('status', {}).get('loadBalancer', {}).get('ingress', [])
        if len(ingress) != 1 or not ingress[0].get('ip'):
            raise ValueError('NTP requires one routed IPv4 address per service')
        addresses.add(str(ipaddress.IPv4Address(ingress[0]['ip'])))
    if not addresses:
        raise ValueError('NICo routed NTP services are missing')
    return sorted(addresses, key=ipaddress.IPv4Address)


def resources(image, upstream, pxe_address, api_address, ntp_addresses=()):
    api_address = str(ipaddress.IPv4Address(api_address))
    pxe_address = str(ipaddress.IPv4Address(pxe_address))
    ntp_records = '\n'.join(f'        {ipaddress.IPv4Address(address)} carbide-ntp.forge nico-ntp.forge'
                            for address in ntp_addresses)
    blocks = []
    for subnet in ["192.168.50"]:
        blocks.append(f""".:53 {{
    bind {subnet}.206
    errors
    hosts {{
        {api_address} nico-api.nico-system
        {api_address} carbide-api.forge nico-api.forge nico-api.nico-system.svc.cluster.local carbide-api.forge-system.svc.cluster.local
        {pxe_address} carbide-pxe.forge nico-pxe.forge carbide-static-pxe.forge nico-pxe.nico-system.svc.cluster.local
{ntp_records}
        fallthrough
    }}
    forward . {upstream}
}}
""")
    blocks.append(f""".:1053 {{
    errors
    hosts {{
        {api_address} nico-api.nico-system
        {api_address} carbide-api.forge nico-api.forge nico-api.nico-system.svc.cluster.local carbide-api.forge-system.svc.cluster.local
        {pxe_address} carbide-pxe.forge nico-pxe.forge carbide-static-pxe.forge nico-pxe.nico-system.svc.cluster.local
{ntp_records}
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
    if resource['data']['kea_config.json'] != rendered:
        kube('patch', 'configmap', 'nico-dhcp-config', '-n', 'nico-system', '--type=merge', '-p',
             json.dumps({'data': {'kea_config.json': rendered}}))
        resource = json.loads(kube('get', 'configmap', 'nico-dhcp-config', '-n', 'nico-system', '-o', 'json'))
    # Helm can restore the original config while retaining our annotations.
    # Hash the desired configuration so the first reconciliation also reloads
    # deployments previously annotated only with the resolver address.
    annotation = 'dante.nvidia.com/dhcp-config-sha256'
    # Include the config revision: Helm can temporarily restore an older
    # value and start a pod with it while preserving this annotation.
    checksum = hashlib.sha256((rendered + resource.get('metadata', {}).get('resourceVersion', '')).encode()).hexdigest()
    kube('patch', 'deployment', 'nico-dhcp', '-n', 'nico-system', '--type=merge', '-p',
         json.dumps({'spec': {'template': {'metadata': {'annotations': {annotation: checksum}}}}}))
    kube('rollout', 'status', 'deployment/nico-dhcp', '-n', 'nico-system', '--timeout=5m')
    applied_path = Path(os.environ['DANTE_DPF_RUNTIME']) / 'backups/kubernetes-after.json'
    if applied_path.exists():
        applied = json.loads(applied_path.read_text())
        applied['nico-system/configmap/nico-dhcp-config']['data']['kea_config.json'] = rendered
        applied['nico-system/deployment/nico-dhcp']['spec']['template']['metadata'].setdefault('annotations', {})[annotation] = checksum
        applied_path.write_text(json.dumps(applied))


def refresh_guest_dns(command):
    """Retry an idempotent resolver refresh across transient guest transitions."""
    attempts = 9
    for attempt in range(1, attempts + 1):
        print(f'Guest DNS refresh {command[4]}: attempt {attempt}/{attempts}', flush=True)
        try:
            subprocess.run(command, text=True, capture_output=True, check=True, timeout=90,
                           stdin=subprocess.DEVNULL)
            return
        except (subprocess.TimeoutExpired, subprocess.CalledProcessError) as error:
            reason = 'timed out after 90s' if isinstance(error, subprocess.TimeoutExpired) else f'exited with status {error.returncode}'
            print(f'Guest DNS refresh {command[4]}: {reason}', flush=True)
            if attempt == attempts:
                raise
            print('Retrying guest DNS refresh in 10s', flush=True)
            time.sleep(10)


def reconcile_agent_dns(corefile, resolver=None):
    # Agents resolve PXE once at startup. Roll only the modeled agent services
    # when the DNS configuration changes, retaining their controller owners.
    dpus = json.loads(kube('get', 'dpus', '-n', 'dpf-operator-system', '-o', 'json'))['items']
    if not dpus:
        return
    expected = {f'device-02-00-00-0{n}-00-01' for n in range(1, 4)}
    if any(dpu['spec']['dpuDeviceName'] not in expected for dpu in dpus):
        raise ValueError('refusing DNS reconciliation for unrelated DPUs')
    if any(dpu.get('status', {}).get('phase') != 'Ready' for dpu in dpus):
        # DPF owns installation and reboot. New guests obtain the updated
        # resolver through DHCP; no guest shell or agent exists yet to refresh.
        print('Deferring guest DNS refresh until DPF installation is Ready')
        return
    tenant_command = [str(Path(os.environ['DANTE_DPF_SOURCE']) / 'examples/nico-local-dpf/guest-dpu-kubectl.sh')]
    def tenant(*args):
        return subprocess.run(tenant_command + list(args), text=True, capture_output=True, check=True).stdout
    # NICo may reboot a provisioned DPU while DPF still reports phase Ready.
    # Refresh only when the corresponding tenant nodes are available too.
    nodes = json.loads(tenant('get', 'nodes', '-o', 'json'))['items']
    ready = {node['metadata']['name'] for node in nodes if any(
        condition['type'] == 'Ready' and condition['status'] == 'True'
        for condition in node.get('status', {}).get('conditions', []))}
    if any(dpu['metadata']['name'] not in ready for dpu in dpus):
        print('Deferring guest DNS refresh until the DPU nodes are Ready')
        return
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
            refresh_guest_dns(command + [script])
    # An agent init container snapshots the guest resolver. Refresh that
    # snapshot after a guest reboot as well as after a DNS config change.
    boots = {node['metadata']['name']: node.get('status', {}).get('nodeInfo', {}).get('bootID', '')
             for node in nodes if node['metadata']['name'] in {dpu['metadata']['name'] for dpu in dpus}}
    digest = hashlib.sha256((corefile + str(resolver) + json.dumps(boots, sort_keys=True)).encode()).hexdigest()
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
    ntp_addresses = routed_ntp_servers(json.loads(kube('get', 'services', '-n', 'nico-system', '-o', 'json')))
    manifest = resources(image,upstream,addresses[0]['ip'],api_addresses[0]['ip'],ntp_addresses)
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
