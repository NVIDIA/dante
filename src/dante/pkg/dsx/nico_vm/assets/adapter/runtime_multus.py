#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Render the installed MicroK8s Multus addon with the selected runtime image."""
import json
import os
from pathlib import Path
import re
import sys
import yaml
from k8s_state import kube
import runtime_images

SOURCE = 'ghcr.io/k8snetworkplumbingwg/multus-cni:v3.9'
MANIFEST = Path('/var/snap/microk8s/common/addons/community/addons/multus/multus.yaml')


def desired(source):
    text = source.replace('$DS_NAME', 'kube-multus-ds').replace('$SNAP_DATA', '/var/snap/microk8s/current')
    if re.search(r'\$[A-Z_]+', text):
        raise ValueError('unsupported MicroK8s Multus template variables')
    resources = [x for x in yaml.safe_load_all(text) if x]
    daemonsets = [x for x in resources if x.get('kind') == 'DaemonSet']
    if len(daemonsets) != 1 or daemonsets[0].get('metadata', {}).get('name') != 'kube-multus-ds':
        raise ValueError('installed MicroK8s Multus manifest changed identity')
    daemon = daemonsets[0]
    spec = daemon['spec']['template']['spec']
    images = [c['image'] for field in ('containers', 'initContainers') for c in spec.get(field, [])]
    if len(images) != 2 or any(image != SOURCE for image in images):
        raise ValueError('installed MicroK8s Multus source image changed; update the explicit mapping and adapter')
    runtime_images.pod(spec)
    return resources, daemon['metadata']['namespace']


def main():
    selected = runtime_images.selection(SOURCE) != SOURCE
    if sys.argv[1] == 'selected':
        return 0 if selected else 3
    if not selected:
        raise ValueError('Multus runtime image was not selected')
    resources, namespace = desired(MANIFEST.read_text())
    runtime_images.preflight(namespace, kube)
    # Persist desired input in the owned runtime so every prepare reconciles
    # the same configured addon, without editing the installed snap addon.
    target = Path(os.environ['DANTE_DPF_RUNTIME']) / 'multus-runtime.yaml'
    target.write_text(yaml.safe_dump_all(resources, sort_keys=False))
    kube('apply', '-f', str(target))
    kube('rollout', 'status', 'daemonset/kube-multus-ds', '-n', namespace, '--timeout=180s')
    return 0


if __name__ == '__main__':
    sys.exit(main())
