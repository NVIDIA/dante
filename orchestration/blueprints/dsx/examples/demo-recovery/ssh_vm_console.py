#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Verify an owned VM console key, then forward an authorized DANTE SSH session."""
import argparse
import base64
import hashlib
import ipaddress
import json
import os
from pathlib import Path
import re
import subprocess
import urllib.parse
import urllib.request


def matching_instance(instances, address, site, tenant):
    matches = [i for i in instances if i.get('siteId') == site and i.get('tenantId') == tenant
               and i.get('status') == 'Ready' and any(address in link.get('ipAddresses', [])
                   for link in i.get('interfaces', []))]
    if len(matches) != 1:
        raise ValueError('Address must belong to one Ready instance in the configured site and tenant')
    return matches[0]


def owned_vm(fleet, serial, stack):
    matches = [m for m in fleet if m.get('smbios_serial') == serial and
               m.get('stack') == stack and m.get('state') == 'running']
    if not serial or len(matches) != 1:
        raise ValueError('Instance must map to one running VM in the owned stack')
    return matches[0]


def latest_console_fingerprint(console):
    # vmctl retains console history across reprovisioning. Do not authorize
    # a prior guest's key just because it appeared earlier in the same log.
    keys = re.findall(r'(?:^|\n)ssh-ed25519 ([A-Za-z0-9+/=]+) ', console)
    if not keys:
        raise ValueError('The owned VM console has no ED25519 host key')
    raw = base64.b64decode(keys[-1], validate=True)
    return 'SHA256:' + base64.b64encode(hashlib.sha256(raw).digest()).decode().rstrip('=')


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('--config', required=True)
    p.add_argument('--address', required=True)
    p.add_argument('--user', required=True)
    args = p.parse_args()
    c = json.loads(Path(args.config).read_text())
    address = str(ipaddress.ip_address(args.address))
    if not any(ipaddress.ip_address(address) in ipaddress.ip_network(n) for n in c['allowed_cidrs']):
        raise ValueError('Address outside the configured demo profile')
    if args.user != c['guest_user'] or not re.fullmatch(r'[a-z_][a-z0-9_-]*[$]?', args.user):
        raise ValueError('Unexpected guest SSH user')
    base = c['rest_base_url'].rstrip('/')
    parsed = urllib.parse.urlsplit(base)
    if parsed.scheme not in ['http', 'https'] or parsed.hostname not in ['127.0.0.1', '::1', 'localhost']:
        raise ValueError('Use the local authorized DANTE REST proxy')
    def get(path):
        with urllib.request.urlopen(base + path, timeout=20) as response:
            return json.load(response)
    instances = []
    for page in range(1, 101):
        query = urllib.parse.urlencode({'siteId': c['site_id'], 'tenantId': c['tenant_id'],
                                       'pageSize': 100, 'pageNumber': page})
        batch = get('/instance?' + query)
        if not isinstance(batch, list):
            raise ValueError('Unexpected instance inventory response')
        instances.extend(batch)
        if len(batch) < 100:
            break
    else:
        raise ValueError('Instance inventory exceeds the bounded lookup')
    instance = matching_instance(instances, address, c['site_id'], c['tenant_id'])
    machine = get('/machine/' + urllib.parse.quote(instance['machineId'], safe=''))
    if machine.get('siteId') != c['site_id'] or machine.get('instanceId') != instance['id']:
        raise ValueError('Machine association changed; refresh the instance')
    fleet = json.loads(subprocess.check_output([c['vm_client'], 'ps', '--format', 'json'], timeout=30))['machines']
    vm = owned_vm(fleet, machine.get('serialNumber'), c['owned_stack'])
    console = subprocess.check_output([c['vm_client'], 'logs', vm['id']], text=True, errors='replace', timeout=15)
    fingerprints = [latest_console_fingerprint(console)]
    command = [c['vm_client'], 'shell', c['control_plane'], '--', 'sudo', '-n', 'python3',
               c['guest_key_verifier'], '--config', c['guest_config'], '--address', address]
    for fingerprint in fingerprints:
        command += ['--console-fingerprint', fingerprint]
    proof = json.loads(subprocess.check_output(command, text=True, timeout=45))
    if proof.get('address') != address or proof.get('fingerprint') not in fingerprints:
        raise ValueError('Guest host key verification returned an unexpected identity')
    command = [c['vm_client'], 'shell', c['control_plane'], '--', 'sudo', '-n', 'env',
               'DANTE_TERMINAL_SESSION=' + os.environ.get('DANTE_TERMINAL_SESSION', '0'),
               c['guest_helper'], '--config', c['guest_config'], '--address', address, '--user', args.user]
    os.execv(command[0], command)


if __name__ == '__main__':
    main()
