#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Publish and restore the v1 NICo VM bundle without a deployment build fallback."""
import copy
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import platform
import re
import shutil
import subprocess
import sys
import tarfile
import tempfile

import yaml

sys.dont_write_bytecode = True

SCHEMA = 'dante.nico-vm-bundle/v1'
DIGEST = re.compile(r'sha256:[0-9a-f]{64}')
REFERENCE = re.compile(r'[a-z0-9][a-z0-9.:-]*/[a-z0-9][a-z0-9._/-]*(?::[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}|@sha256:[0-9a-f]{64})')
DISKS = {'host-blank': 'nico-local-dpf/host', 'host-os': 'nico-local-dpf/host-os',
         'dpu-target': 'nico-local-dpf/dpu-target', 'dpu-os': 'nico-local-dpf/dpu-os',
         'fabric': 'nico-local-dpf/fabric:latest', 'bmc': 'nico-local/bmc-aarch64'}
OUTPUTS = ('bin', 'boot-artifacts', 'install-images', 'cni')


def host_architecture():
    architecture = {"aarch64": "arm64", "arm64": "arm64", "x86_64": "amd64", "amd64": "amd64"}.get(platform.machine())
    if architecture is None:
        raise ValueError("NICo VM bundles require an AMD64 or ARM64 host")
    return architecture


def disk_tags(architecture):
    if architecture not in ("amd64", "arm64"):
        raise ValueError("unsupported VM bundle host architecture")
    return dict(DISKS, bmc="nico-local/bmc-x86_64" if architecture == "amd64" else DISKS["bmc"])


def run(*args):
    return subprocess.check_output(list(map(str, args)), text=True).strip()


def sha(path):
    digest = hashlib.sha256()
    with path.open('rb') as stream:
        for block in iter(lambda: stream.read(1024 * 1024), b''):
            digest.update(block)
    return 'sha256:' + digest.hexdigest()


def repository(ref):
    if not REFERENCE.fullmatch(ref):
        raise ValueError('bundle requires an explicit OCI tag or sha256 digest')
    return ref.split('@')[0].rsplit(':', 1)[0] if '@' not in ref else ref.split('@')[0]


def skopeo(operation, *args):
    command = ['skopeo', operation]
    auth = Path(os.environ.get('DOCKER_CONFIG', str(Path.home() / '.docker'))) / 'config.json'
    if auth.is_file():
        command += ['--authfile', str(auth)]
    return run(*command, *args)


def resolve(ref, plain_http):
    command = ['skopeo', 'inspect', '--raw', '--tls-verify=' + str(not plain_http).lower()]
    auth = Path(os.environ.get('DOCKER_CONFIG', str(Path.home() / '.docker'))) / 'config.json'
    if auth.is_file():
        command += ['--authfile', str(auth)]
    raw = subprocess.check_output(command + ['docker://' + ref])
    digest = 'sha256:' + hashlib.sha256(raw).hexdigest()
    return repository(ref) + '@' + digest


def copy_oci(source, destination, source_http=False, destination_http=False):
    skopeo('copy', '--all', '--preserve-digests',
           '--src-tls-verify=' + str(not source_http).lower(),
           '--dest-tls-verify=' + str(not destination_http).lower(), source, destination)


def blob(layout, data):
    digest = 'sha256:' + hashlib.sha256(data).hexdigest()
    path = layout / 'blobs/sha256' / digest.split(':')[1]
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_bytes(data)
    return {'digest': digest, 'size': len(data)}


def write_layout(payload, layout, architecture="arm64"):
    layout.mkdir()
    (layout / 'oci-layout').write_text('{"imageLayoutVersion":"1.0.0"}')
    archive = layout / 'layer.tar'
    with tarfile.open(archive, 'w') as tar:
        for p in sorted(payload.rglob('*')):
            if p.is_symlink() or not (p.is_file() or p.is_dir()):
                raise ValueError('bundle payload must contain only regular files and directories')
            if p.is_file():
                info = tar.gettarinfo(str(p), str(p.relative_to(payload)))
                info.uid = info.gid = info.mtime = 0
                info.uname = info.gname = ''
                with p.open('rb') as stream:
                    tar.addfile(info, stream)
    digest = sha(archive)
    layer = {'mediaType': 'application/vnd.oci.image.layer.v1.tar', 'digest': digest, 'size': archive.stat().st_size}
    config = blob(layout, json.dumps({'architecture': architecture, 'os': 'linux',
                                    'rootfs': {'type': 'layers', 'diff_ids': [digest]},
                                    'config': {'Labels': {'io.dante.bundle.schema': SCHEMA}}}).encode())
    config['mediaType'] = 'application/vnd.oci.image.config.v1+json'
    archive.rename(layout / 'blobs/sha256' / digest.split(':')[1])
    manifest = blob(layout, json.dumps({'schemaVersion': 2, 'mediaType': 'application/vnd.oci.image.manifest.v1+json',
                                      'config': config, 'layers': [layer]}).encode())
    manifest['mediaType'] = 'application/vnd.oci.image.manifest.v1+json'
    (layout / 'index.json').write_text(json.dumps({'schemaVersion': 2, 'manifests': [manifest]}))


def read_blob(layout, descriptor):
    digest = descriptor['digest']
    if not DIGEST.fullmatch(digest):
        raise ValueError('invalid bundle blob digest')
    path = layout / 'blobs/sha256' / digest.split(':')[1]
    if path.is_symlink() or path.stat().st_size != descriptor['size'] or sha(path) != digest:
        raise ValueError('bundle blob integrity check failed')
    return path


def unpack_layout(layout, destination):
    index = json.loads((layout / 'index.json').read_text())
    if len(index['manifests']) != 1:
        raise ValueError('bundle must contain one architecture-specific manifest')
    manifest = json.loads(read_blob(layout, index['manifests'][0]).read_text())
    config = json.loads(read_blob(layout, manifest['config']).read_text())
    if config.get('config', {}).get('Labels', {}).get('io.dante.bundle.schema') != SCHEMA or len(manifest['layers']) != 1:
        raise ValueError('not a v1 NICo VM bundle')
    layer = read_blob(layout, manifest['layers'][0])
    with tarfile.open(layer) as tar:
        names = set()
        for member in tar:
            name = Path(member.name)
            if name.is_absolute() or '..' in name.parts or member.name in names or not member.isfile():
                raise ValueError('unsafe bundle archive member')
            names.add(member.name)
            target = destination / name
            target.parent.mkdir(parents=True, exist_ok=True)
            with tar.extractfile(member) as source, target.open('xb') as output:
                shutil.copyfileobj(source, output)
            target.chmod(member.mode & 0o755)


def load_module(path):
    spec = importlib.util.spec_from_file_location(path.stem.replace('-', '_'), path)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


def publish(working, reference, plain_http):
    if '@' in reference:
        raise ValueError('publication requires a tag')
    namespace = repository(reference) + '-artifacts'
    runtime = working / 'dpf/runtime'
    if runtime.is_symlink() or (runtime / '.dante-owned').is_symlink() or (runtime / '.dante-owned').read_text().strip() != str(runtime):
        raise ValueError('owned runtime required')
    if any((runtime / name).exists() for name in ('activated', 'stack-owned', 'destroyed', '.bundle-incomplete')):
        raise ValueError('bundle publication requires a complete inactive build workspace')
    load_module(Path(__file__).with_name('runtime_artifacts.py')).main('check', runtime)
    config = json.loads((runtime / 'config.json').read_text())
    built = yaml.safe_load((runtime / 'source/examples/nico-local-dpf/deploy-vm.yaml').read_text())
    if config.get('bfb_mode') == 'stock-rshim' or any(name.startswith('rshim-') for name in built['devices']):
        raise ValueError('v1 VM bundles support repository BFB mode only; stock-rshim requires a source build')
    architecture = host_architecture()
    vm = [working / 'bin/vm', '--state-dir', working / 'state']
    with tempfile.TemporaryDirectory(prefix='dante-vm-bundle-') as temporary:
        root = Path(temporary)
        payload = root / 'payload'
        payload.mkdir()
        snapshot = Path((runtime / 'snapshot').read_text())
        shutil.copytree(snapshot, payload / 'snapshot')
        shutil.copyfile(config['scout_binary_path'], payload / 'scout')
        for name in OUTPUTS:
            shutil.copytree(runtime / name, payload / 'outputs' / name)
        firmware = {}
        for name, machine in built['vms'].items():
            value = machine.get('firmware')
            if isinstance(value, str) and value.startswith('/'):
                original = Path(value)
                relative = Path(name + '.fd')
                target = payload / 'firmware' / relative
                target.parent.mkdir(parents=True, exist_ok=True)
                shutil.copyfile(original, target)
                firmware[str(relative)] = sha(target)
        disks = {}
        for name, tag in disk_tags(architecture).items():
            destination = namespace + '/disks/' + name + ':' + sha(runtime / 'runtime-artifacts.json').split(':')[1]
            digest = run(*vm, 'image', 'push', tag, destination)
            if not DIGEST.fullmatch(digest):
                raise ValueError('VM publication returned no digest')
            pinned = repository(destination) + '@' + digest
            metadata = json.loads(run(*vm, 'image', 'inspect', pinned))
            expected_arch = 'arm64' if name in ('dpu-os', 'dpu-target') else architecture
            actual_arch = {'aarch64': 'arm64', 'arm64': 'arm64', 'x86_64': 'amd64', 'amd64': 'amd64'}.get(metadata.get('arch'))
            if metadata.get('manifest_digest') != digest or actual_arch != expected_arch or not DIGEST.fullmatch(metadata.get('vm_hash', '')):
                raise ValueError('published VM disk has inconsistent identity or architecture')
            disks[name] = pinned
        devices = {}
        for name, item in built['devices'].items():
            source = item['image']
            digest = source.split('@')[-1]
            if not DIGEST.fullmatch(digest):
                raise ValueError('device package must be pinned')
            destination = namespace + '/devices/' + name + ':' + digest.split(':')[1]
            copy_oci('docker://' + source, 'docker://' + destination, True, plain_http)
            devices[name] = repository(destination) + '@' + digest
        # These VM-facing containers are required even when Kubernetes services
        # themselves come from a separately selected NICo/DPF chart bundle.
        prefix = config['registry']
        pxe_repo = config['pxe_artifact_base_image'].split('@')[0]
        if pxe_repo.rfind(':') > pxe_repo.rfind('/'):
            pxe_repo = pxe_repo.rsplit(':', 1)[0]
        refs = [prefix + '/bmc-mock:nico-local', prefix + '/nico:' + config['image_tag'],
                pxe_repo + ':' + config['image_tag'] + '-dpf-pxe-static',
                pxe_repo + ':' + config['image_tag'] + '-dpf-pxe']
        chart = yaml.safe_load((runtime / 'source/examples/nico-local-dpf/src/dpu-hardware-chart/Chart.yaml').read_text())
        refs.append(prefix + '/' + chart['name'] + ':' + chart['version'])
        containers = {}
        for number, source in enumerate(refs):
            if not source.startswith(prefix + '/'):
                raise ValueError('VM runtime container must be under the configured staging registry')
            pinned = resolve(source, True)
            digest = pinned.split('@')[1]
            destination = namespace + '/runtime-' + str(number) + ':' + digest.split(':')[1]
            copy_oci('docker://' + pinned, 'docker://' + destination, True, plain_http)
            containers[source[len(prefix) + 1:]] = repository(destination) + '@' + digest
        manifest = {'schema': SCHEMA, 'architecture': architecture, 'config': config, 'disks': disks,
                    'devices': devices, 'containers': containers, 'firmware': firmware}
        (payload / 'bundle.json').write_text(json.dumps(manifest, sort_keys=True))
        write_layout(payload, root / 'oci', architecture)
        copy_oci('oci:' + str(root / 'oci'), 'docker://' + reference, False, plain_http)
        print('DANTE_VM_BUNDLE=' + resolve(reference, plain_http))


def validate_manifest(manifest):
    if manifest.get('schema') != SCHEMA or manifest.get('architecture') not in ('amd64', 'arm64'):
        raise ValueError('unsupported VM bundle schema or architecture')
    if manifest.get('config', {}).get('bfb_mode', 'repository') not in ('', 'auto', 'repository'):
        raise ValueError('v1 VM bundles support repository BFB mode only')
    if set(manifest.get('disks', {})) != set(DISKS):
        raise ValueError('VM bundle is missing disks')
    expected = {f'{kind}-{n}' for kind in ('mlx5nic', 'board-power') for n in (1, 2, 3)}
    if set(manifest.get('devices', {})) != expected or not manifest.get('containers') or not manifest.get('firmware'):
        raise ValueError('VM bundle is missing device, firmware or runtime artifacts')
    for group in ('disks', 'devices', 'containers'):
        for ref in manifest[group].values():
            repository(ref)
            if '@' not in ref:
                raise ValueError('bundle dependencies must be digest pinned')
    firmware_names = {'nico-local-dpf-tor.fd'} | {f'nico-local-dpf-{role}-{n}.fd' for role in ('host', 'dpu', 'host-bmc', 'dpu-bmc') for n in (1, 2, 3)}
    if set(manifest['firmware']) != firmware_names:
        raise ValueError('VM bundle must provide firmware for every machine')
    for name in manifest['firmware']:
        if Path(name).is_absolute() or '..' in Path(name).parts:
            raise ValueError('invalid firmware path')
    for suffix in manifest['containers']:
        if not REFERENCE.fullmatch('registry.invalid/' + suffix) or '@' in suffix or '..' in Path(suffix).parts:
            raise ValueError('invalid runtime container destination')


def restore(working, reference, plain_http, requested):
    if requested.get('bfb_mode') not in (None, '', 'auto', 'repository'):
        raise ValueError('requested BFB mode differs from the repository-mode VM bundle')
    runtime = working / 'dpf/runtime'
    pinned = resolve(reference, plain_http)
    if runtime.exists():
        marker = runtime / 'bundle-selection.json'
        owner = runtime / '.dante-owned'
        if runtime.is_symlink() or owner.is_symlink() or not owner.is_file() or owner.read_text().strip() != str(runtime):
            raise ValueError('refusing an unowned VM runtime')
        if not marker.is_file() or json.loads(marker.read_text()).get('digest') != pinned:
            raise ValueError('existing runtime uses different artifacts; destroy it before selecting a bundle')
        load_module(Path(__file__).with_name('runtime_artifacts.py')).main('check', runtime)
        return
    architecture = host_architecture()
    with tempfile.TemporaryDirectory(prefix='dante-vm-bundle-') as temporary:
        root = Path(temporary)
        copy_oci('docker://' + pinned, 'oci:' + str(root / 'oci'), plain_http, False)
        payload = root / 'payload'
        payload.mkdir()
        unpack_layout(root / 'oci', payload)
        manifest = json.loads((payload / 'bundle.json').read_text())
        validate_manifest(manifest)
        if manifest['architecture'] != architecture:
            raise ValueError('VM bundle architecture differs from the deployment host')
        for field in ('image_tag', 'chart_version'):
            if requested[field] != manifest['config'][field]:
                raise ValueError(field + ' differs from the selected VM bundle')
        # Keep the bundle's immutable source snapshot, not the build host paths.
        snapshot = working / 'dpf/bundles' / pinned.split('@sha256:')[1] / 'snapshot'
        snapshot.parent.mkdir(parents=True, exist_ok=True)
        if not snapshot.exists():
            shutil.copytree(payload / 'snapshot', snapshot)
        runtime.mkdir(mode=0o700)
        (runtime / '.dante-owned').write_text(str(runtime))
        (runtime / '.bundle-incomplete').touch()
        requested = copy.deepcopy(requested)
        # Legacy v1 bundles predate mode selection and contain the six-image
        # repository profile. Do not reinterpret them as stock-rshim on ARM.
        requested['bfb_mode'] = 'repository'
        scout = runtime / 'scout'
        shutil.copyfile(payload / 'scout', scout)
        requested['scout_binary_path'] = str(scout)
        load_module(snapshot / 'dante/configure.py').prepare(runtime, snapshot, requested)
        for name in OUTPUTS:
            destination = runtime / name
            # configure.py owns these links; no arbitrary bundle path is followed.
            destination.resolve().mkdir(parents=True, exist_ok=True)
            shutil.copytree(payload / 'outputs' / name, destination, dirs_exist_ok=True)
        for name, digest in manifest['firmware'].items():
            source = payload / 'firmware' / name
            if sha(source) != digest:
                raise ValueError('firmware checksum mismatch')
            target = runtime / 'firmware' / name
            target.parent.mkdir(parents=True, exist_ok=True)
            if target.is_symlink():
                target.unlink()
            shutil.copyfile(source, target)
        vm = [working / 'bin/vm', '--state-dir', working / 'state']
        for name, tag in disk_tags(architecture).items():
            run(*vm, 'image', 'pull', manifest['disks'][name], '--tag', tag)
        for suffix, source in manifest['containers'].items():
            copy_oci('docker://' + source, 'docker://' + requested['registry'] + '/' + suffix, plain_http, True)
        source_stack = runtime / 'source/examples/nico-local-dpf/vm.yaml'
        stack = yaml.safe_load(source_stack.read_text())
        for name, item in stack['vms'].items():
            item['firmware'] = str(runtime / 'firmware' / (name + '.fd'))
        source_stack.write_text(yaml.safe_dump(stack, sort_keys=False))
        for name, item in stack['devices'].items():
            item.pop('build', None)
            item['image'] = manifest['devices'][name]
        for item in stack['vms'].values():
            if isinstance(item.get('image'), dict):
                item['image'] = item['image']['tag']
        destination = source_stack.with_name('deploy-vm.yaml')
        destination.write_text(yaml.safe_dump(stack, sort_keys=False))
        destination.with_suffix('.source.sha256').write_text(sha(source_stack).split(':')[1] + '\n')
        # The CNI payload contains no credentials; publish its unchanged image
        # through the copied adapter against the deployment registry.
        run(runtime / 'source/examples/nico-local-dpf/cni-image/publish.sh', runtime / 'cni')
        load_module(Path(__file__).with_name('runtime_artifacts.py')).main('record', runtime)
        (runtime / 'bundle-selection.json').write_text(json.dumps({'reference': reference, 'digest': pinned}))
        (runtime / '.bundle-incomplete').unlink()


def check_selection(working, reference):
    runtime = working / 'dpf/runtime'
    owner = runtime / '.dante-owned'
    if runtime.is_symlink() or owner.is_symlink() or owner.read_text().strip() != str(runtime):
        raise ValueError('refusing an unowned VM runtime')
    selection = json.loads((runtime / 'bundle-selection.json').read_text())
    if reference not in (selection['reference'], selection['digest']) or (runtime / '.bundle-incomplete').exists():
        raise ValueError('prepared VM bundle differs from deployment selection; run prepare-nico-dpf')


if __name__ == '__main__':
    mode, working, reference, plain_http = sys.argv[1:5]
    import fcntl
    working = Path(working)
    if working.is_symlink() or (working / 'dpf').is_symlink():
        raise ValueError('bundle ownership paths must not be symlinks')
    (working / 'dpf').mkdir(parents=True, exist_ok=True)
    with (working / 'dpf/lifecycle.lock').open('a') as lock:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        if mode == 'publish':
            publish(working, reference, plain_http == 'true')
        elif mode == 'check':
            check_selection(working, reference)
        elif mode == 'restore':
            restore(working, reference, plain_http == 'true', json.loads(os.environ['DANTE_DPF_CONFIG']))
        else:
            raise ValueError('expected publish or restore')
