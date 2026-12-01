# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Capture a read-only course snapshot through the local DANTE proxy.

Only GET requests are issued. No credentials or registration tokens are retained.
Run after verifying the source revision used by the deployment separately.
"""
import argparse
import datetime
import json
import pathlib
import re
import urllib.error
import urllib.parse
import urllib.request

SENSITIVE = re.compile(r'password|token|secret|credential|private.?key|createdby|updatedby', re.I)


def sanitize(value):
    if isinstance(value, dict):
        return {k: sanitize(v) for k, v in value.items() if not SENSITIVE.search(k)}
    if isinstance(value, list):
        return [sanitize(v) for v in value]
    return value


def capture(base, org, workspace="", ui_url=""):
    parsed = urllib.parse.urlsplit(base)
    if parsed.scheme not in ("http", "https") or not parsed.netloc:
        raise ValueError("--base must be an absolute HTTP(S) URL")
    ui_url = ui_url or urllib.parse.urlunsplit((parsed.scheme, parsed.netloc, "/nico-ui/", "", "sites"))
    observations = {}
    prefix = '/v2/org/' + urllib.parse.quote(org, safe='') + '/nico/'

    def get(operation, resource, query=None):
        path = prefix + resource
        if query:
            path += '?' + urllib.parse.urlencode(query)
        at = datetime.datetime.now(datetime.timezone.utc).isoformat()
        try:
            with urllib.request.urlopen(urllib.request.Request(base + path, method='GET'), timeout=25) as response:
                code = response.status
                value = json.load(response)
        except urllib.error.HTTPError as error:
            code = error.code
            try:
                value = json.loads(error.read(8192))
            except ValueError:
                value = {'message': error.reason}
        observation = {'method': 'GET', 'path': path, 'status': code, 'observedAt': at, 'body': sanitize(value)}
        observations[operation] = observation
        return value if code == 200 else None

    sites = get('get-all-site', 'site')
    if not sites:
        raise RuntimeError('A registered site is required to capture this deployment')
    site = sites[0]
    query = {'siteId': site['id']}
    resources = {
        'get-current-tenant': 'tenant/current',
        'get-current-infrastructure-provider': 'infrastructure-provider/current',
        'get-all-tenant-account': 'tenant/account',
        'get-all-machine': 'machine', 'get-all-dpu-machines': 'dpu',
        'get-all-site-explorer-endpoint': 'site-explorer/endpoint',
        'get-all-expected-machine': 'expected-machine', 'get-all-expected-rack': 'expected-rack',
        'get-all-expected-switch': 'expected-switch', 'get-all-expected-power-shelf': 'expected-power-shelf',
        'get-all-rack': 'rack', 'validate-racks': 'rack/validation',
        'get-all-instance-type': 'instance/type', 'get-all-allocation': 'allocation',
        'get-all-ipblock': 'ipblock', 'get-all-vpc': 'vpc',
        'get-all-vpc-prefix': 'vpc-prefix', 'get-all-subnet': 'subnet',
        'get-all-operating-system': 'operating-system', 'get-all-instance': 'instance',
        'get-all-ipxe-template': 'ipxe-template',
        'get-all-network-security-group': 'network-security-group',
        'get-all-ssh-key': 'sshkey', 'get-all-ssh-key-group': 'sshkeygroup',
    }
    values = {}
    for operation, resource in resources.items():
        # Current-identity and template endpoints are not site-scoped.
        q = None if resource in ['tenant/current', 'infrastructure-provider/current', 'tenant/account',
                                 'ipxe-template', 'sshkey', 'sshkeygroup',
                                 'instance', 'vpc-prefix', 'subnet'] else query
        values[resource] = get(operation, resource, q)
    machines = values['machine'] or []
    dpus = values['dpu'] or []
    if machines:
        host_id = urllib.parse.quote(machines[0]['id'], safe='')
        get('get-machine', 'machine/' + host_id)
        get('get-dpu-machines', 'machine/' + host_id + '/dpu')
        get('get-all-machine-health-report', 'machine/' + host_id + '/health-report')
    if dpus:
        get('get-dpu-machine', 'dpu/' + urllib.parse.quote(dpus[0]['id'], safe=''), query)
    expected = values['expected-machine'] or []
    if expected:
        get('get-expected-machine', 'expected-machine/' + expected[0]['id'])
    get('get-site', 'site/' + site['id'])
    accounts = values['tenant/account'] or []
    if accounts:
        get('get-tenant-account', 'tenant/account/' + accounts[0]['id'])
    blocks = values['ipblock'] or []
    if blocks:
        get('get-ipblock', 'ipblock/' + blocks[0]['id'])
    templates = values['ipxe-template'] or []
    template = next((x for x in templates if x['name'] == 'kernel-initrd'), None)
    if template:
        get('get-ipxe-template', 'ipxe-template/' + template['id'])
    tenant = values['tenant/current'] or {}
    provider = values['infrastructure-provider/current'] or {}
    return {
        'baseUrl': base, 'uiUrl': ui_url, 'org': org,
        'workspace': workspace,
        'observedAt': datetime.datetime.now(datetime.timezone.utc).isoformat(),
        'site': sanitize(site), 'tenantId': tenant.get('id'), 'providerId': provider.get('id'),
        'accountId': accounts[0]['id'] if accounts else None,
        'hostIds': [m['id'] for m in sorted(machines, key=lambda m: m.get('serialNumber', ''))],
        # API collection ordering is independent: associate by identity, never by index.
        'dpuIds': [next((d['id'] for d in dpus if d.get('hostMachineId') == m['id']), None)
                   for m in sorted(machines, key=lambda m: m.get('serialNumber', ''))],
        'expectedMachineIds': [next((x['id'] for x in expected if x.get('machineId') == m['id']), None)
                               for m in sorted(machines, key=lambda m: m.get('serialNumber', ''))],
        'ipBlockId': blocks[0]['id'] if blocks else None,
        'ipxeTemplateId': template['id'] if template else None,
        'counts': {k: len(v) if isinstance(v, list) else None for k, v in values.items()},
        'observations': observations,
    }


if __name__ == '__main__':
    parser = argparse.ArgumentParser()
    parser.add_argument('--base', required=True)
    parser.add_argument('--workspace', default='')
    parser.add_argument('--ui-url', default='')
    parser.add_argument('--output', type=pathlib.Path, required=True)
    parser.add_argument('--org', default='test-org')
    args = parser.parse_args()
    snapshot = capture(args.base.rstrip('/'), args.org, args.workspace, args.ui_url)
    args.output.write_text(
        '// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.\n'
        '// SPDX-License-Identifier: Apache-2.0\n'
        '/* Sanitized GET observations; a snapshot, not continuous monitoring. */\n' +
        'window.DSX_DEPLOYMENT = ' + json.dumps(snapshot, separators=(',', ':')) + ';\n')
    print(json.dumps({'observedAt': snapshot['observedAt'], 'counts': snapshot['counts'],
                      'http': {k: v['status'] for k, v in snapshot['observations'].items()}}, indent=2))
