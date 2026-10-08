#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Apply an explicit VM-lab controller retry interval without image changes."""
import hashlib
import json
from pathlib import Path
import sys
from core_values import set_values
from k8s_state import kube


def configure(runtime, seconds):
    if seconds < 300:
        raise ValueError('discovery retry must be at least 300 seconds')
    name = 'nico-api-site-config-files'
    resource = json.loads(kube('get', 'configmap', name, '-n', 'nico-system', '-o', 'json'))
    data = resource['data']
    keys = [key for key in ('nico-api-site-config.toml', 'carbide-api-site-config.toml') if key in data]
    if not keys:
        raise ValueError('NICo controller configuration is missing')
    updated = {key: set_values(data[key], {'machine_state_controller': {
        'failure_retry_time': str(seconds) + 's'}}) for key in keys}
    before_path = runtime / 'backups/kubernetes-before.json'
    after_path = runtime / 'backups/kubernetes-after.json'
    before, after = json.loads(before_path.read_text()), json.loads(after_path.read_text())
    identity = 'nico-system/configmap/' + name
    if identity not in before:
        before[identity] = resource
        before_path.write_text(json.dumps(before))
    after[identity] = json.loads(json.dumps(resource))
    after[identity]['data'].update(updated)
    annotation = 'dante.nvidia.com/discovery-retry-sha256'
    digest = hashlib.sha256(json.dumps(updated, sort_keys=True).encode()).hexdigest()
    api = after['nico-system/deployment/nico-api']
    api['spec']['template']['metadata'].setdefault('annotations', {})[annotation] = digest
    after_path.write_text(json.dumps(after))
    if any(data[key] != value for key, value in updated.items()):
        kube('patch', 'configmap', name, '-n', 'nico-system', '--type=merge', '-p',
             json.dumps({'metadata': {'resourceVersion': resource['metadata']['resourceVersion']}, 'data': updated}))
    # A deterministic annotation resumes an interrupted rollout without
    # restarting the API on every deployment.
    kube('patch', 'deployment', 'nico-api', '-n', 'nico-system', '--type=merge', '-p',
         json.dumps({'spec': {'template': {'metadata': {'annotations': {
             'dante.nvidia.com/discovery-retry-sha256': digest}}}}}))
    kube('rollout', 'status', 'deployment/nico-api', '-n', 'nico-system', '--timeout=5m')
    # Existing gRPC clients can remain attached to a terminating API pod whose
    # admission gate is closed. Wait for its connections to drain before enrolling.
    deployment = json.loads(kube('get', 'deployment', 'nico-api', '-n', 'nico-system', '-o', 'json'))
    labels = deployment['spec']['selector']['matchLabels']
    selector = ','.join(key+'='+value for key,value in sorted(labels.items()))
    if not selector:
        raise ValueError('NICo API deployment pod selector is missing')
    pods = json.loads(kube('get', 'pods', '-n', 'nico-system', '-l', selector, '-o', 'json'))
    for pod in pods['items']:
        if pod['metadata'].get('deletionTimestamp'):
            timeout = pod['spec'].get('terminationGracePeriodSeconds', 30) + 60
            kube('wait', '--for=delete', 'pod/'+pod['metadata']['name'], '-n', 'nico-system', f'--timeout={timeout}s')


if __name__ == '__main__':
    configure(Path(sys.argv[1]), int(sys.argv[2]))
