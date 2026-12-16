#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Export a selected distribution as OCI, recording resolved container inputs."""
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
import tarfile

from assemble import relative, sha256


def resolve_image(reference):
    if re.fullmatch(r'[^\s@]+@sha256:[0-9a-f]{64}', reference):
        return reference
    result = subprocess.check_output(['docker', 'buildx', 'imagetools', 'inspect', reference, '--format', '{{json .Manifest}}'], text=True, timeout=180)
    digest = json.loads(result)['digest']
    if not re.fullmatch(r'sha256:[0-9a-f]{64}', digest):
        raise ValueError('container image did not resolve to an immutable digest')
    return reference.split('@')[0] + '@' + digest


def oci_digest(archive):
    with tarfile.open(archive) as stream:
        index = json.load(stream.extractfile('index.json'))
        manifests = index.get('manifests', [])
        if len(manifests) != 1:
            raise ValueError('expected a single OCI image descriptor')
        digest = manifests[0]['digest']
        if not re.fullmatch(r'sha256:[0-9a-f]{64}', digest):
            raise ValueError('invalid OCI descriptor digest')
        payload = stream.extractfile('blobs/sha256/' + digest.split(':')[1]).read()
        if hashlib.sha256(payload).hexdigest() != digest.split(':')[1]:
            raise ValueError('OCI descriptor checksum mismatch')
        return digest


def build_container(stage, declaration, platform):
    if platform not in ('linux/amd64', 'linux/arm64'):
        raise ValueError('select one supported Linux platform')
    recipe = stage / relative(declaration['file'])
    inputs = {key: {'requested': value, 'resolved': resolve_image(value)} for key, value in sorted(declaration['images'].items())}
    output = stage / 'artifacts'
    output.mkdir(exist_ok=True)
    archive = output / 'image.oci.tar'
    metadata = output / 'container-metadata.json'
    command = ['docker', 'buildx', 'build', '--file', str(recipe), '--platform', platform,
               '--provenance=mode=max', '--metadata-file', str(metadata),
               '--output', 'type=oci,dest=' + str(archive)]
    if declaration.get('target'):
        command.extend(['--target', declaration['target']])
    if os.environ.get('ACTIONS_RUNTIME_TOKEN'):
        scope = json.loads((stage / 'build-manifest.json').read_text())['blueprint'] + '-' + platform.split('/')[1]
        command.extend(['--cache-from', 'type=gha,scope=' + scope])
        if os.environ.get('DANTE_CONTAINER_CACHE_WRITE') == 'true':
            command.extend(['--cache-to', 'type=gha,mode=max,scope=' + scope])
    for key, value in inputs.items():
        if not re.fullmatch(r'[A-Z][A-Z0-9_]*', key):
            raise ValueError('invalid container image argument')
        command.extend(['--build-arg', key + '=' + value['resolved']])
    subprocess.run([*command, str(stage)], check=True)
    record = json.loads((stage / 'build-manifest.json').read_text())
    record['artifacts']['image'] = {'digest': oci_digest(archive), 'sha256': sha256(archive),
                                    'path': archive.relative_to(stage).as_posix(), 'platform': platform}
    record['container_inputs'] = inputs
    record['container_recipe_sha256'] = sha256(recipe)
    record['artifacts']['buildkit_metadata'] = {'path': metadata.relative_to(stage).as_posix(), 'sha256': sha256(metadata)}
    (stage / 'build-manifest.json').write_text(json.dumps(record, indent=2, sort_keys=True) + '\n')
    return archive
