#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Apply persisted runtime image selections to adapter-owned desired Pods."""
import json
import os


def canonical(image):
    first = image.split('/', 1)[0]
    if '/' not in image or ('.' not in first and ':' not in first and first != 'localhost'):
        image = 'docker.io/' + image
    if image.startswith('docker.io/') and '/' not in image[len('docker.io/'):]:
        image = 'docker.io/library/' + image[len('docker.io/'):]
    if '@' not in image and ':' not in image.rsplit('/', 1)[-1]:
        image += ':latest'
    return image


def configuration():
    return json.loads(os.environ.get('DANTE_RUNTIME_IMAGES_JSON', '{}'))


def selection(image):
    cfg = configuration()
    for source, target in (cfg.get('images') or {}).items():
        if canonical(source) == canonical(image):
            return target
    return image


def pod(spec):
    cfg = configuration()
    destinations = set((cfg.get('images') or {}).values())
    matched = False
    for field in ('containers', 'initContainers'):
        for container in spec.get(field, []):
            image = container.get('image', '')
            container['image'] = selection(image)
            matched |= container['image'] in destinations
    if matched:
        required = cfg['architecture']
        selector = spec.setdefault('nodeSelector', {})
        if selector.get('kubernetes.io/arch', required) != required:
            raise ValueError('runtime image architecture conflicts with adapter Pod')
        selector['kubernetes.io/arch'] = required
        secrets = spec.setdefault('imagePullSecrets', [])
        entry = {'name': cfg['pull_secret_name']}
        if entry not in secrets:
            secrets.append(entry)
    return spec


def preflight(namespace, kube):
    cfg = configuration()
    nodes = json.loads(kube('get', 'nodes', '-o', 'json'))
    if not any(n.get('status', {}).get('nodeInfo', {}).get('architecture') == cfg['architecture'] for n in nodes.get('items', [])):
        raise ValueError('no target Kubernetes node matches runtime image architecture')
    kube('get', 'secret', cfg['pull_secret_name'], '-n', namespace, '-o', 'name')
