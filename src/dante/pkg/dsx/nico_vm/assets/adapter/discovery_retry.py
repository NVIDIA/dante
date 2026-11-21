#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Apply explicit VM-lab controller timers without image changes."""
import hashlib
import json
from pathlib import Path
import sys
from core_values import set_values
from k8s_state import kube


def configure(runtime, seconds, power_down_wait=0, iteration=0, exploration=0, preingestion=0,
              machine_validation=True):
    """Set each nonzero timer; zero preserves the deployed value.

    machine_validation False turns NICo's machine validation off; True
    preserves the deployed setting.
    """
    if seconds and seconds < 300:
        raise ValueError('discovery retry must be at least 300 seconds')
    if min(power_down_wait, iteration, exploration, preingestion) < 0:
        raise ValueError('controller timers must not be negative')
    tables = {}
    if seconds:
        tables.setdefault('machine_state_controller', {})['failure_retry_time'] = str(seconds) + 's'
    if power_down_wait:
        tables.setdefault('machine_state_controller', {})['power_down_wait'] = str(power_down_wait) + 's'
    if iteration:
        tables['machine_state_controller.controller'] = {'iteration_time': str(iteration) + 's'}
    # Site Explorer and preingestion each advance a discovered BMC by one
    # step per run, so a machine is created several runs after it is expected.
    if exploration:
        tables['site_explorer'] = {'run_interval': str(exploration) + 's'}
    if preingestion:
        tables['firmware_global'] = {'run_interval': str(preingestion) + 's'}
    if not machine_validation:
        tables['machine_validation_config'] = {'enabled': False}
    if not tables:
        return
    name = 'nico-api-site-config-files'
    resource = json.loads(kube('get', 'configmap', name, '-n', 'nico-system', '-o', 'json'))
    data = resource['data']
    keys = [key for key in ('nico-api-site-config.toml', 'carbide-api-site-config.toml') if key in data]
    if not keys:
        raise ValueError('NICo controller configuration is missing')
    updated = {key: set_values(data[key], tables) for key in keys}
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
    configure(Path(sys.argv[1]), *map(int, sys.argv[2:7]), machine_validation=sys.argv[7] != 'false')
