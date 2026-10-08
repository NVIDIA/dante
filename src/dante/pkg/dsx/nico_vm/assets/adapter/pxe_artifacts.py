# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Keep chart and simulator boot artifacts in the same PXE serving volume."""
import json
import os
from pathlib import Path
from k8s_state import kube

ROOT = '/forge-boot-artifacts/blobs/internal'


def reconcile():
    deployment = json.loads(kube('get', 'deployment', 'nico-pxe', '-n', 'nico-system', '-o', 'json'))
    spec = deployment['spec']['template']['spec']
    if deployment['metadata'].get('annotations', {}).get('meta.helm.sh/release-name') != 'nico':
        raise ValueError('refusing to reconcile an unrelated PXE deployment')
    volumes = {volume['name'] for volume in spec.get('volumes', [])}
    if 'boot-artifacts' not in volumes or 'nico-local-boot-artifacts' not in volumes:
        raise ValueError('PXE requires the chart and simulator artifact volumes')
    changes = {}
    for group, names in [('initContainers', ['nico-local-pxe-artifacts']),
                         ('containers', ['nico-pxe', 'nico-local-pxe-http-80'])]:
        for name in names:
            matches = [container for container in spec.get(group, []) if container['name'] == name]
            if len(matches) != 1:
                raise ValueError('modeled PXE container is missing: ' + name)
            mounts = matches[0].get('volumeMounts', [])
            existing = [mount for mount in mounts if mount['mountPath'] == ROOT]
            if existing:
                if len(existing) != 1 or existing[0]['name'] != 'boot-artifacts' or existing[0].get('subPath'):
                    raise ValueError('PXE artifact path has an unrelated volume mount')
                continue
            changes.setdefault(group, []).append({'name': name, 'volumeMounts': [
                {'name': 'boot-artifacts', 'mountPath': ROOT}]})
    if changes:
        kube('patch', 'deployment', 'nico-pxe', '-n', 'nico-system', '--type=strategic', '-p',
             json.dumps({'spec': {'template': {'spec': changes}}}))
    kube('rollout', 'status', 'deployment/nico-pxe', '-n', 'nico-system', '--timeout=5m')
    # Preserve the guarded detach baseline while recording this adapter change.
    path = Path(os.environ['DANTE_DPF_RUNTIME']) / 'backups/kubernetes-after.json'
    if path.exists():
        applied = json.loads(path.read_text())
        applied['nico-system/deployment/nico-pxe'] = json.loads(kube(
            'get', 'deployment', 'nico-pxe', '-n', 'nico-system', '-o', 'json'))
        path.write_text(json.dumps(applied))


if __name__ == '__main__':
    reconcile()
