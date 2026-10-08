#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Publish a built DPF runtime's immutable inputs, excluding deployment state."""
import gzip
import hashlib
import io
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import tarfile
import tempfile

import yaml

sys.dont_write_bytecode = True
import runtime_artifacts

DIGEST = re.compile(r"sha256:[0-9a-f]{64}")
PAYLOAD = tuple(name for name in runtime_artifacts.REQUIRED
                if name.startswith(('bin/', 'boot-artifacts/', 'install-images/')))
PAYLOAD += ('cni/cni-image.tar.gz', 'cni/cni-image.id')


def authenticated(args):
    args = list(args)
    auth = Path(os.environ.get('DOCKER_CONFIG', str(Path.home() / '.docker'))) / 'config.json'
    if auth.is_file():
        if args[0] == 'oras':
            args.extend(['--from-registry-config', str(auth), '--to-registry-config', str(auth)] if args[1] == 'cp' else ['--registry-config', str(auth)])
        if args[0] == 'skopeo': args.extend(['--authfile', str(auth)])
    return args


def command(*args):
    return subprocess.check_output(authenticated(args), text=True).strip()


def resolve(reference):
    digest = command('oras', 'resolve', reference)
    if not DIGEST.fullmatch(digest):
        raise ValueError('registry did not return a digest for ' + reference)
    return digest


def file_bytes(path):
    if not path.is_file() or not path.stat().st_size:
        raise ValueError('missing runtime payload: ' + str(path))
    return path.read_bytes()


def prepare(runtime, images, destination, devices):
    """Validate the entire local closure before the first registry mutation."""
    runtime = Path(runtime)
    for marker in ('activated', 'stack-owned', 'destroyed'):
        if (runtime / marker).exists():
            raise ValueError('publish an inactive build workspace, not deployment state: ' + marker)
    runtime_artifacts.main('check', runtime)
    stack = yaml.safe_load((runtime / 'source/examples/nico-local-dpf/deploy-vm.yaml').read_text())
    selected = {item['image']: item['destination'] for item in images}
    if len(selected) != len(images):
        raise ValueError('duplicate local VM image selection')
    required = {'nico-local-dpf/dpu-os', 'nico-local-dpf/host-os'}
    for vm in stack['vms'].values():
        image = vm['image']
        if not isinstance(image, str):
            raise ValueError('deployment stack must contain resolved image names')
        required.add(image)
    missing = sorted(required - selected.keys())
    if missing:
        raise ValueError('VM publication omits runtime images: ' + ', '.join(missing))
    config = json.loads((runtime / 'config.json').read_text())
    snapshot = Path((runtime / 'snapshot').read_text().strip()).name
    if not re.fullmatch(r'[0-9a-f]{64}', snapshot):
        raise ValueError('runtime has no embedded snapshot identity')
    namespace, tag = destination.rsplit(':', 1)
    namespace = namespace.rsplit('/', 1)[0]
    payload = {}
    for name in PAYLOAD:
        path = runtime / name
        payload[name] = (file_bytes(path), 0o755 if os.access(path, os.X_OK) else 0o644)
    # Firmware is part of the boot closure, even when installed outside runtime.
    firmware = {}
    for name, vm in stack['vms'].items():
        path = Path(vm['firmware'])
        data = file_bytes(path)
        relative = 'firmware/' + hashlib.sha256(data).hexdigest() + '.fd'
        payload[relative] = (data, 0o644)
        firmware[name] = relative
    packages = {}
    available = {entry['name']: entry for entry in devices if entry.get('stack') == stack['name']}
    for name in stack.get('devices', {}):
        device = available.get(stack['name'] + '/' + name, {})
        digest = device.get('image_digest', '')
        if device.get('phase') != 'ready' or not DIGEST.fullmatch(digest):
            raise ValueError('device package is not ready: ' + name)
        if not re.fullmatch(r'[a-z0-9][a-z0-9_-]*', name):
            raise ValueError('unsafe device name')
        packages[name] = {'digest': digest, 'reference': namespace + '/nico-dpf-device-' + name + ':' + tag}
    base = config['pxe_artifact_base_image']
    repository = base.split('@', 1)[0]
    if repository.rfind(':') > repository.rfind('/'):
        repository = repository.rsplit(':', 1)[0]
    containers = {
        'pxe-static': {'source': repository + ':' + config['image_tag'] + '-dpf-pxe-static'},
        'pxe': {'source': repository + ':' + config['image_tag'] + '-dpf-pxe'},
        'cni': {'source': config['registry'].split('/', 1)[0] + '/' + (runtime / 'cni/cni-cluster.ref').read_text().strip().split('/', 1)[1]},
    }
    for name, item in containers.items():
        # Only the task's loopback build registry is eligible for HTTP transport.
        if item['source'].split('/', 1)[0] not in ('127.0.0.1:5000', 'localhost:5000'):
            raise ValueError('runtime publication expects the local staging registry: ' + name)
        item['reference'] = namespace + '/nico-dpf-' + name + ':' + tag
    metadata = {'version': 'v1', 'platform': 'linux/arm64', 'snapshot_sha256': snapshot,
                'source_revision': config['image_tag'], 'images': selected,
                'devices': packages, 'containers': containers, 'firmware': firmware,
                'charts': {'nico-local-dpu-hardware': {
                    'source': config['registry'] + '/nico-local-dpu-hardware:' + config.get('chart_version', '1.0.0'),
                    'reference': namespace + '/nico-dpf-hardware-chart:' + tag}}}
    return metadata, payload


def archive(metadata, payload):
    metadata = dict(metadata, files={name: {'sha256': hashlib.sha256(data).hexdigest(), 'mode': mode}
                                    for name, (data, mode) in sorted(payload.items())})
    files = dict(payload)
    files['runtime.json'] = (json.dumps(metadata, sort_keys=True).encode() + b'\n', 0o644)
    output = io.BytesIO()
    with gzip.GzipFile(fileobj=output, mode='wb', mtime=0, filename='') as compressed:
        with tarfile.open(fileobj=compressed, mode='w') as tar:
            for name, (data, mode) in sorted(files.items()):
                entry = tarfile.TarInfo(name)
                entry.size, entry.mode, entry.mtime = len(data), mode, 0
                tar.addfile(entry, io.BytesIO(data))
    return output.getvalue()


def publish(request, output):
    vm, state = request['vm_binary_path'], request['state_directory']
    cli = [vm, '--state-dir', state]
    devices = json.loads(command(*cli, 'device', 'list'))
    metadata, payload = prepare(request['runtime_directory'], request['images'], request['runtime_destination'], devices)
    # Resolve all staging inputs before publishing any VM image.
    for item in metadata['containers'].values():
        raw = subprocess.check_output(authenticated(['skopeo', 'inspect', '--raw', '--tls-verify=false', 'docker://' + item['source']]))
        item['digest'] = 'sha256:' + hashlib.sha256(raw).hexdigest()
    for item in metadata['charts'].values():
        item['digest'] = command('oras', 'resolve', '--plain-http', item['source'])
        if not DIGEST.fullmatch(item['digest']):
            raise ValueError('invalid staged hardware chart digest')
    artifacts = []
    for image in request['images']:
        subprocess.run([*cli, 'image', 'push', image['image'], image['destination']], check=True)
        artifacts.append({'kind': 'images', 'name': image['image'], 'reference': image['destination'],
                          'digest': resolve(image['destination']), 'platform': 'linux/arm64'})
    for name, device in metadata['devices'].items():
        subprocess.run([*cli, 'devices', 'push', device['digest'], device['reference']], check=True)
        if resolve(device['reference']) != device['digest']:
            raise ValueError('published device digest changed: ' + name)
        artifacts.append(dict(device, kind='devices', name=name, platform='linux/arm64'))
    for name, item in metadata['containers'].items():
        ensure_container(item)
        artifacts.append({'kind': 'containers', 'name': name, 'reference': item['reference'], 'digest': item['digest']})
        del item['source']  # Staging URLs are never deployment inputs.
    for name, item in metadata['charts'].items():
        if manifest(item['reference']) is None:
            subprocess.run(authenticated(['oras', 'cp', '--from-plain-http',
                           item['source'].rsplit(':', 1)[0] + '@' + item['digest'], item['reference']]), check=True)
        if resolve(item['reference']) != item['digest']:
            raise ValueError('published hardware chart digest differs')
        artifacts.append({'kind': 'charts', 'name': name, 'reference': item['reference'], 'digest': item['digest']})
        del item['source']
    # Record immutable image/device references in the runtime descriptor.
    for item in artifacts:
        if item['kind'] == 'images':
            metadata['images'][item['name']] = item['reference'].rsplit(':', 1)[0] + '@' + item['digest']
    data = archive(metadata, payload)
    reference = request['runtime_destination']
    with tempfile.TemporaryDirectory(prefix='dante-runtime-publication-') as directory:
        path = Path(directory) / 'runtime.tar.gz'
        path.write_bytes(data)
        digest = 'sha256:' + hashlib.sha256(data).hexdigest()
        existing = manifest(reference)
        if existing is not None:
            if existing.get('artifactType') != 'application/vnd.nvidia.dante.nicovm.runtime.v1' or [x.get('digest') for x in existing.get('layers', [])] != [digest]:
                raise ValueError('refusing to replace a different published runtime: ' + reference)
        else:
            subprocess.run(authenticated(['oras', 'push', '--artifact-type', 'application/vnd.nvidia.dante.nicovm.runtime.v1',
                            reference, 'runtime.tar.gz:application/gzip']), cwd=directory, check=True)
        artifacts.append({'kind': 'runtime', 'name': 'nico-dpf', 'reference': reference,
                          'digest': resolve(reference), 'platform': 'linux/arm64'})
    Path(output).write_text(json.dumps({'artifacts': artifacts, 'complete': True}, sort_keys=True))


def manifest(reference):
    result = subprocess.run(authenticated(['oras', 'manifest', 'fetch', reference]), text=True, capture_output=True)
    if result.returncode == 0:
        return json.loads(result.stdout)
    # Authentication and transport failures must never be mistaken for a miss.
    if not re.search(r'(?i)(manifest_unknown|manifest unknown|name_unknown|: not found\s*$)', result.stderr):
        raise ValueError('cannot inspect publication destination: ' + reference + ': ' + result.stderr.strip())
    return None


def ensure_container(item):
    existing = manifest(item['reference'])
    if existing is not None:
        if resolve(item['reference']) != item['digest']:
            raise ValueError('refusing to replace a different runtime image: ' + item['reference'])
        return
    repository = item['source'].split('@', 1)[0]
    if repository.rfind(':') > repository.rfind('/'):
        repository = repository.rsplit(':', 1)[0]
    source = repository + '@' + item['digest']
    subprocess.run(authenticated(['skopeo', 'copy', '--preserve-digests', '--src-tls-verify=false',
                    'docker://' + source, 'docker://' + item['reference']]), check=True)
    if resolve(item['reference']) != item['digest']:
        raise ValueError('published runtime image digest changed')


if __name__ == '__main__':
    publish(json.loads(Path(sys.argv[1]).read_text()), sys.argv[2])
