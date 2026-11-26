#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Connect the existing MicroK8s host to the imported ToR service gateway."""
import importlib.util
import ipaddress
import json
import os
from pathlib import Path
import subprocess
import sys
import time


def run(*args, input=None):
    return subprocess.run(args, input=input, text=True, capture_output=True, check=True).stdout


def load(example, name):
    spec = importlib.util.spec_from_file_location(name, example/(name + '.py'))
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


def route(prefix, gateway):
    # All routes are tied to the owned fabric bridge and disappear with it.
    # Refuse an independently configured route instead of replacing it.
    prefix = str(ipaddress.IPv4Network(prefix))
    gateway = str(ipaddress.IPv4Address(gateway))
    current = json.loads(run('ip', '-j', 'route', 'show', 'exact', prefix))
    if current:
        if len(current) != 1 or current[0].get('dev') != 'nico-vm-fabric' or current[0].get('gateway') != gateway:
            raise ValueError('existing route conflicts with DPF provisioning: ' + prefix)
        return
    run('sudo', '-n', 'ip', 'route', 'add', prefix, 'via', gateway, 'dev', 'nico-vm-fabric')


def reconcile_gateway(vm):
    def guest(*args):
        return run(vm, 'shell', 'nico-local-dpf-tor', '--', 'sudo', '-n', *args)
    unit = 'nico-local-evpn-gateway.service'
    timer = 'nico-local-evpn-gateway.timer'
    try:
        guest('systemctl', 'start', unit)
        return
    except subprocess.CalledProcessError:
        diagnostics = guest('tail', '-n', '200', '/var/log/frr/frr.log')
        if 'lock already taken on DS:running' not in diagnostics:
            raise
    # A crashed mgmtd can retain a frontend session's running-datastore lock.
    # Recover the imported ToR's FRR once, with its gateway timer quiesced.
    print('Recovering the modeled ToR from a stale FRR configuration lock')
    guest('systemctl', 'stop', timer)
    try:
        guest('systemctl', 'stop', unit)
        guest('systemctl', 'restart', 'frr.service')
        # systemctl restart returns before bgpd's configuration socket is
        # necessarily ready. Bound convergence instead of racing its startup.
        for attempt in range(15):
            try:
                summary = json.loads(guest('vtysh', '-c', 'show bgp ipv4 unicast summary json'))
                if summary.get('as') != 65000:
                    raise ValueError('modeled ToR BGP is not ready after FRR recovery')
                guest('systemctl', 'start', unit)
                break
            except (subprocess.CalledProcessError, ValueError):
                if attempt == 14:
                    raise
                time.sleep(2)
    finally:
        guest('systemctl', 'start', timer)


def discover_admin_settings(admin, dpu, count, attempts=60):
    """Read a complete set of Ready HBN configurations during a rolling update."""
    if attempts < 1:
        raise ValueError('HBN admin VRF discovery attempts must be positive')
    for attempt in range(1, attempts + 1):
        pods = json.loads(run(*dpu, 'get', 'pods', '-o', 'json'))['items']
        ready = []
        for pod in pods:
            if pod['metadata'].get('deletionTimestamp'):
                continue
            statuses = pod.get('status', {}).get('containerStatuses', [])
            if any(c['name'] == 'doca-hbn' and c['ready'] for c in statuses):
                ready.append(pod)
        nodes = {pod['spec']['nodeName'] for pod in ready}
        reason = f'{len(ready)} Ready HBN pods on {len(nodes)} nodes, expected {count}'
        if len(ready) == len(nodes) == count:
            configs = []
            for pod in ready:
                name = pod['metadata']['name']
                try:
                    configs.append(run(*dpu, 'exec', name, '-c', 'doca-hbn', '--',
                                       'vtysh', '-c', 'show running-config'))
                except subprocess.CalledProcessError as error:
                    stderr = (error.stderr or '').strip()
                    reason = f'{name}: {stderr or error}'
                    transient = (f'pods "{name}" not found', 'container not found',
                                 'container is not running', 'podinitializing',
                                 'failed to connect to any daemons')
                    lower = stderr.lower()
                    # A Ready pod can outlive a brief kubelet restart while
                    # guest DNS/network settings converge. Retry only this
                    # read-only exec transport failure, never configuration
                    # writes, authorization failures, or arbitrary FRR errors.
                    kubelet_refused = ('error sending request:' in lower and '/exec/' in lower
                                       and 'dial tcp ' in lower and 'connect: connection refused' in lower)
                    if not kubelet_refused and not any(message in lower for message in transient):
                        raise RuntimeError(reason) from error
                    break
            else:
                try:
                    return admin.combine(configs, count)
                except ValueError as error:
                    if str(error) not in ('expected one HBN admin VRF exporting route-target :50400',
                                          'HBN has not installed admin host routes'):
                        raise
                    reason = str(error)
        print(f'HBN admin VRF discovery {attempt}/{attempts}: {reason}', flush=True)
        if attempt < attempts:
            time.sleep(10)
    raise RuntimeError(f'HBN admin VRF discovery exhausted: {reason}')


def widen_metallb_asn_format(kube):
    """Declare MetalLB BGP ASNs as int64 where the installed CRD says int32.

    MetalLB through 0.15 bounds 32-bit unsigned ASNs with format int32.
    Kubernetes 1.35 and later enforce that format, so every BGPPeer is
    rejected. MetalLB main declares the same fields as int64.
    """
    crd = json.loads(run(*kube, 'get', 'crd', 'bgppeers.metallb.io', '-o', 'json'))
    patch = []
    for index, version in enumerate(crd['spec']['versions']):
        properties = version['schema']['openAPIV3Schema']['properties']['spec']['properties']
        for field in ('myASN', 'peerASN'):
            schema = properties.get(field, {})
            if schema.get('format') == 'int32' and schema.get('maximum', 0) > 2**31 - 1:
                patch.append({'op': 'replace', 'value': 'int64', 'path':
                    f'/spec/versions/{index}/schema/openAPIV3Schema/properties/spec/properties/{field}/format'})
    if patch:
        run(*kube, 'patch', 'crd', 'bgppeers.metallb.io', '--type=json', '-p', json.dumps(patch))
    return len(patch)


def main(phase):
    example = Path(os.environ['DANTE_DPF_SOURCE'])/'examples/nico-local-dpf'
    vm = os.environ['VM_BIN']
    kube = [os.environ['KUBECTL_BIN'], '--kubeconfig', os.environ['KUBECONFIG'], '--request-timeout=30s']
    transit = os.environ.get('NICO_LOCAL_PROVISIONING_TRANSIT_CIDR', '10.125.0.0/30')
    uplink = load(example, 'configure-service-uplink')
    configurations = uplink.configuration(os.environ)
    tor, control = map(str, ipaddress.IPv4Network(transit).hosts())
    bridge = json.loads(run('ip', '-j', 'link', 'show', 'dev', 'nico-vm-fabric'))
    if len(bridge) != 1 or bridge[0].get('ifalias') != 'dante-nico-dpf:' + os.environ['DANTE_DPF_RUNTIME']:
        raise ValueError('DPF fabric bridge ownership changed')
    if phase == 'setup':
        if Path('/proc/sys/net/ipv4/ip_forward').read_text().strip() != '1':
            raise ValueError('MicroK8s host must enable IPv4 forwarding')
        nodes = json.loads(run(*kube, 'get', 'nodes', '-o', 'json'))['items']
        if len(nodes) != 1:
            raise ValueError('DPF service BGP requires a single-node MicroK8s cluster')
        bgp = load(example, 'configure-service-bgp')
        manifest = bgp.resources(transit, nodes[0]['metadata']['labels']['kubernetes.io/hostname'])
        # A dedicated name keeps this workspace separate from upstream lab use.
        for resource in manifest['items']:
            resource['metadata']['name'] = 'dante-nico-tor'
        manifest['items'][1]['spec']['peers'] = ['dante-nico-tor']
        payload = json.dumps(manifest)
        if os.environ.get('DANTE_DPF_WIDEN_METALLB_ASN') == 'true':
            widen_metallb_asn_format(kube)
        run(*kube, 'apply', '--dry-run=server', '-f', '-', input=payload)
        pools = json.loads(run(*kube, 'get', 'ipaddresspools', '-n', 'metallb-system', '-o', 'json'))
        names = {p['metadata']['name'] for p in pools['items']}
        if not {'vip-pool-internal', 'vip-pool-external'} <= names:
            raise ValueError('NICo internal and external MetalLB pools must exist')
        pools = {'items': [{'metadata': {'name': p['metadata']['name']}, 'spec': {'addresses': p['spec']['addresses']}} for p in pools['items']]}
        current = json.loads(run('ip', '-j', 'route', 'show', 'exact', transit))
        if any(item.get('dev') != 'nico-vm-fabric' for item in current):
            raise ValueError('provisioning transit overlaps an existing host route')
        run('sudo', '-n', 'ip', 'address', 'replace', control + '/30', 'dev', 'nico-vm-fabric')
        tenant = str(ipaddress.IPv4Network(os.environ.get('NICO_LOCAL_TENANT_IP_PREFIX', '10.123.0.0') + '/' + os.environ.get('NICO_LOCAL_VPC_PREFIX_LENGTH', '29')))
        route(tenant, tor)
        run(vm, 'shell', 'nico-local-dpf-tor', '--', 'sudo', '-n', 'sh', '-ec',
            'printf "%s\\n" "$1" > /etc/nico-local-tenant-prefix', 'sh', tenant)
        run(vm, 'shell', 'nico-local-dpf-tor', '--', 'sudo', '-n', 'sh', '-ec', uplink.guest_script(*configurations['tor']))
        run(vm, 'shell', 'nico-local-dpf-tor', '--', 'sudo', '-n', '/usr/local/libexec/nico-local-service-bgp', control, json.dumps(pools))
        run(*kube, 'apply', '-f', '-', input=payload)
        run(sys.executable, str(example/'configure-routed-pxe.py'))
    elif phase == 'admin':
        admin = load(example, 'configure-admin-gateway')
        dpu = [str(example/'guest-dpu-kubectl.sh'), '--request-timeout=30s', '-n', os.environ.get('NICO_LOCAL_DPF_NAMESPACE', 'dpf-operator-system')]
        settings = discover_admin_settings(admin, dpu, int(os.environ['NICO_LOCAL_HOST_COUNT']))
        for prefix in settings['prefixes']:
            route(prefix, tor)
        reconcile_gateway(vm)
    else:
        raise ValueError('expected setup or admin phase')


if __name__ == '__main__':
    main(sys.argv[1])
