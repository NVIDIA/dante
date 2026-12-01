#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Read workshop-native DPF evidence on the cluster host; never changes resources."""
import argparse
import datetime
import json
import re
import shlex
import subprocess


def collect(args):
    kubectl = shlex.split(args.kubectl)

    def run(*parameters):
        return subprocess.run(kubectl + list(parameters), check=True, capture_output=True,
                              text=True, timeout=60).stdout

    namespace = json.loads(run('get', 'namespace', args.core_namespace, '-o', 'json'))
    database_pod = args.core_namespace + '-pg-0'
    database = 'nico_simulator'
    if args.site_agent_namespace:
        core = args.core_service
        agent = json.loads(run('-n', args.site_agent_namespace, 'get', 'configmap',
                               'nico-rest-site-agent-config', '-o', 'json'))['data']
        expected_host = f'{core}.{args.core_namespace}.svc.cluster.local'
        if (agent['CLUSTER_ID'] != args.site_id or
                agent['CORE_GRPC_ADDRESS'] not in {expected_host + ':1079', expected_host + '.:1079'}):
            raise ValueError('Site agent and Core service do not match the requested site')
        deployment = json.loads(run('-n', args.core_namespace, 'get', 'deployment', core, '-o', 'json'))
        service = json.loads(run('-n', args.core_namespace, 'get', 'service', core, '-o', 'json'))
        template = deployment['spec']['template']
        selector = service['spec'].get('selector')
        if not selector or any(template['metadata']['labels'].get(k) != v for k, v in selector.items()):
            raise ValueError('Core service does not select the requested deployment')
        refs = {e['name']: e['valueFrom']['configMapKeyRef'] for c in template['spec']['containers']
                for e in c.get('env', []) if e['name'] in {'DATASTORE_NAME', 'DATASTORE_HOST'}}
        def resolve(name):
            ref = refs[name]
            config = json.loads(run('-n', args.core_namespace, 'get', 'configmap', ref['name'], '-o', 'json'))
            return config['data'][ref['key']]
        database = resolve('DATASTORE_NAME')
        host = resolve('DATASTORE_HOST').rstrip('.').split('.')
        if len(host) < 2 or host[1] != args.database_namespace or not re.fullmatch(r'[a-zA-Z0-9_]+', database):
            raise ValueError('Core database configuration does not match the selected database namespace')
        endpoints = json.loads(run('-n', args.database_namespace, 'get', 'endpoints', host[0], '-o', 'json'))
        pods = {a['targetRef']['name'] for subset in endpoints.get('subsets', [])
                for a in subset.get('addresses', []) if a.get('targetRef', {}).get('kind') == 'Pod'}
        if len(pods) != 1:
            raise ValueError('Core database service must resolve to one primary pod')
        database_pod = pods.pop()
    elif namespace['metadata'].get('annotations', {}).get('dante.nvidia.com/site-id') != args.site_id:
        raise ValueError('Core namespace does not belong to the requested workshop site')
    ids = args.host_id + args.dpu_id
    if len(ids) != 6 or len(args.host_id) != 3 or len(set(ids)) != 6 or not all(re.fullmatch(r'[a-zA-Z0-9-]+', i) for i in ids):
        raise ValueError('Supply the three distinct host and three distinct DPU IDs from NICo')
    host_ids = ','.join("'" + i + "'" for i in args.host_id)
    sql = f"BEGIN READ ONLY; SELECT json_build_object('id',id,'dpf',dpf) FROM machines WHERE id::text IN ({host_ids}); COMMIT;"
    rows = run('-n', args.database_namespace, 'exec', database_pod, '--',
               'psql', '-U', 'postgres', '-d', database, '-At', '-v', 'ON_ERROR_STOP=1', '-c', sql)
    machines = [json.loads(line) for line in rows.splitlines() if line.startswith('{')]
    hosts = [m for m in machines if m['id'] in args.host_id]
    # Keep all matching DPF resources: duplicates must fail acceptance rather than
    # selecting whichever matching resource happens to be Ready.
    resources = json.loads(run('get', 'dpus.provisioning.dpu.nvidia.com', '-A', '-o', 'json'))['items']
    dpus = []
    for resource in resources:
        meta, status = resource['metadata'], resource.get('status', {})
        machine_id = meta.get('labels', {}).get('carbide.nvidia.com/dpu-machine-id')
        if machine_id not in args.dpu_id:
            continue
        dpus.append(dict(machineId=machine_id, name=meta['name'], namespace=meta['namespace'],
                         uid=meta['uid'], generation=meta['generation'],
                         observedGeneration=status.get('observedGeneration'), phase=status.get('phase'),
                         operationalReady=next((c.get('status') for c in status.get('operationalConditions', [])
                                                if c.get('type') == 'OperationalReady'), None),
                         conditions=[{k: c.get(k) for k in ('type', 'status', 'observedGeneration')}
                                     for c in status.get('conditions', [])]))
    return dict(source='nico-native-and-dpf-kubernetes', siteId=args.site_id,
                coreNamespaceUID=namespace['metadata']['uid'],
                observedAt=datetime.datetime.now(datetime.timezone.utc).isoformat(), hosts=hosts, dpus=dpus)


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--site-id', required=True)
    parser.add_argument('--core-namespace', required=True)
    parser.add_argument('--site-agent-namespace', help='Namespace of the site agent paired with the shared Core')
    parser.add_argument('--core-service', default='nico-api')
    parser.add_argument('--database-namespace', default='postgres')
    parser.add_argument('--host-id', action='append', required=True)
    parser.add_argument('--dpu-id', action='append', required=True)
    parser.add_argument('--kubectl', default='sudo -n microk8s kubectl')
    print(json.dumps(collect(parser.parse_args()), indent=2))
