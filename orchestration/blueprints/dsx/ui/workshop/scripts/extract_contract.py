# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Extract the course's complete resource CRUD contract; makes no network calls."""
import argparse
import copy
import hashlib
import json
import pathlib
import re
import subprocess

import yaml

# OpenAPI uses YAML 1.2 scalars. PyYAML's YAML 1.1 loader otherwise converts
# legitimate power-state strings "on", "off" and "On" to booleans.
class OpenAPILoader(yaml.SafeLoader):
    yaml_implicit_resolvers = copy.deepcopy(yaml.SafeLoader.yaml_implicit_resolvers)


for first, rules in OpenAPILoader.yaml_implicit_resolvers.items():
    OpenAPILoader.yaml_implicit_resolvers[first] = [
        (tag, pattern) for tag, pattern in rules if tag != 'tag:yaml.org,2002:bool'
    ]
OpenAPILoader.add_implicit_resolver(
    'tag:yaml.org,2002:bool', re.compile(r'^(?:true|True|TRUE|false|False|FALSE)$'), list('tTfF'))

ROOTS = [
    'site', 'site-explorer/endpoint', 'expected-machine', 'expected-rack',
    'expected-switch', 'expected-power-shelf', 'machine', 'dpu', 'rack',
    'instance/type', 'allocation', 'ipblock', 'vpc', 'vpc-prefix', 'subnet',
    'operating-system', 'instance', 'tenant/account', 'ipxe-template',
    'network-security-group', 'sshkey', 'sshkeygroup',
]
# Association and lifecycle operations needed for the course dependency chain.
# Identity-provider configuration is outside this course's resource CRUD scope.
EXTRA = {
    'tenant/current', 'infrastructure-provider/current', 'rack/validation',
    'site-explorer/endpoint/action', 'machine/{machineId}/dpu',
    'machine/{machineId}/health-report', 'machine/{machineId}/power',
    'machine/{machineId}/health-report/{source}',
    'machine/{machineId}/status-history', 'rack/{id}/task',
    'rack/{id}/validation', 'rack/{id}/power',
    'instance/type/{instanceTypeId}/machine',
    'instance/type/{instanceTypeId}/machine/{machineAssociationId}',
    'allocation/{allocationId}/constraint/{allocationConstraintId}',
    'ipblock/{ipBlockId}/derived', 'vpc/{vpcId}/virtualization',
    'instance/{instanceId}/status-history',
    'instance/{instanceId}/interface',
}


def extract(spec, raw, source, commit):
    def resolve(value):
        if isinstance(value, dict) and '$ref' in value:
            result = spec
            for part in value['$ref'].removeprefix('#/').split('/'):
                result = result[part]
            return {**result, **{k: v for k, v in value.items() if k != '$ref'}}
        return value

    ops = {}
    for path, item in spec['paths'].items():
        if '/nico/' not in path:
            continue
        tail = path.split('/nico/', 1)[1]
        resource = next((root for root in sorted(ROOTS, key=len, reverse=True)
                         if tail == root or
                         (tail.startswith(root + '/{') and
                          tail[len(root) + 1:].count('/') == 0)), None)
        if not resource and tail not in EXTRA:
            continue
        resource = resource or next((root for root in sorted(ROOTS, key=len, reverse=True)
                                    if tail.startswith(root + '/')), tail)
        for method, op in item.items():
            if method not in ['get', 'post', 'patch', 'put', 'delete']:
                continue
            content = op.get('requestBody', {}).get('content', {}).get('application/json', {})
            parameters = [resolve(p) for p in item.get('parameters', []) + op.get('parameters', [])]
            responses = {code: resolve(response) for code, response in op.get('responses', {}).items()}
            ops[op['operationId']] = {
                'resource': resource, 'method': method.upper(), 'path': path,
                'summary': op.get('summary', ''), 'description': op.get('description', ''),
                'parameters': parameters, 'schema': content.get('schema'),
                'responses': list(responses), 'responseDetails': responses,
                'security': op.get('security', spec.get('security', [])),
                'requestBodyRequired': op.get('requestBody', {}).get('required', False),
            }
    # Keep the workshop's DPU introduction consistent in the API explorer and
    # lesson downloads. Preserve the upstream workflow and authorization paragraphs.
    omissions = 'The API omits private and sensitive Core configuration fields.'
    if 'get-dpu-machines' in ops:
        operation = ops['get-dpu-machines']
        _, separator, details = operation['description'].partition('\n\n')
        operation['description'] = (
            'Retrieve DPU Machines attached to the host Machine, including network '
            'configuration fields exposed by the REST API. ' + omissions + separator + details)
    schemas = spec['components']['schemas'].copy()
    if 'DpuNetworkConfig' in schemas:
        schemas['DpuNetworkConfig'] = {
            **schemas['DpuNetworkConfig'],
            'description': 'Network configuration fields exposed for a DPU Machine. ' + omissions,
        }
    return {
        'source': source, 'commit': commit, 'sha256': hashlib.sha256(raw).hexdigest(),
        'version': spec['info']['version'], 'operations': ops,
        'schemas': schemas,
        'securitySchemes': spec['components'].get('securitySchemes', {}),
    }


if __name__ == '__main__':
    parser = argparse.ArgumentParser()
    parser.add_argument('--source', required=True)
    parser.add_argument('--spec', help='Exact deployed spec file, rather than the checkout HEAD')
    parser.add_argument('--commit', help='Revision verified for --spec')
    args = parser.parse_args()
    root = pathlib.Path(args.source)
    path = pathlib.Path(args.spec) if args.spec else root / 'rest-api/openapi/spec.yaml'
    if args.spec and not args.commit:
        parser.error('--spec requires --commit; do not label a snapshot with an unrelated checkout HEAD')
    raw = path.read_bytes()
    commit = args.commit or subprocess.check_output(['git', '-C', str(root), 'rev-parse', 'HEAD'], text=True).strip()
    metadata = extract(yaml.load(raw, Loader=OpenAPILoader), raw, str(root), commit)
    pathlib.Path('assets/contract.js').write_text(
        '// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.\n'
        '// SPDX-License-Identifier: Apache-2.0\n'
        '/* DSX Services source metadata. Apache-2.0; see NOTICE. */\nwindow.NICO_CONTRACT = ' +
        json.dumps(metadata, separators=(',', ':')) + ';\n')
    print(f'Extracted {len(metadata["operations"])} operations; API {metadata["version"]}; source {commit}')
