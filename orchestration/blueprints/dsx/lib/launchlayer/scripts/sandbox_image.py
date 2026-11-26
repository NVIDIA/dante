#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Verify a pre-staged OCI pause image, then import before a worker joins."""
import base64
import copy
import fcntl
import hashlib
import json
import os
from pathlib import Path
import platform
import re
import stat
import subprocess
import sys
import tarfile
import tempfile
import time
import tomllib
import urllib.request

MAX_ARCHIVE = 128 * 1024 * 1024
CONFIG_PATH = Path('/etc/containerd/config.toml')
KUBELET_CONFIG = Path('/etc/kubernetes/kubelet.conf')
LOCK_PATH = Path('/run/dante-sandbox-image.lock')
CRI_ENDPOINT = 'unix:///run/containerd/containerd.sock'


class SandboxError(RuntimeError):
    pass


def command(arguments):
    result = subprocess.run(arguments, capture_output=True, timeout=120)
    if result.returncode:
        raise SandboxError('sandbox command failed: ' + arguments[0])
    return result.stdout


def download(config, destination):
    class NoRedirect(urllib.request.HTTPRedirectHandler):
        def redirect_request(self, req, fp, code, msg, headers, newurl):
            raise SandboxError('sandbox archive redirects are not allowed')
    digest, length = hashlib.sha256(), 0
    deadline = time.monotonic() + 60
    opener = urllib.request.build_opener(NoRedirect())
    with opener.open(config['archive_url'], timeout=30) as response, destination.open('xb') as output:
        while block := response.read(1024 * 1024):
            length += len(block)
            if time.monotonic() > deadline:
                raise SandboxError('sandbox archive download exceeded 60 seconds')
            if length > MAX_ARCHIVE:
                raise SandboxError('sandbox archive exceeds 128 MiB')
            digest.update(block)
            output.write(block)
    if length == 0 or digest.hexdigest() != config['archive_sha256']:
        raise SandboxError('sandbox archive checksum does not match')


def verify_archive(archive, image, architecture):
    if architecture not in ('arm64', 'amd64'):
        raise SandboxError('unsupported worker architecture')
    with tarfile.open(archive, 'r:') as bundle:
        names = set()
        for count, member in enumerate(bundle):
            name = member.name.rstrip('/')
            if count > 4096 or name in names or member.issym() or member.islnk() or not (member.isfile() or member.isdir()):
                raise SandboxError('invalid OCI archive member')
            if name not in ('index.json', 'oci-layout', 'blobs', 'blobs/sha256') and not re.fullmatch(r'blobs/sha256/[a-f0-9]{64}', name):
                raise SandboxError('invalid OCI archive path')
            names.add(name)
        def read_json(name):
            member = bundle.getmember(name)
            if not member.isfile() or member.size > 4 * 1024 * 1024:
                raise SandboxError('invalid OCI metadata size/type')
            with bundle.extractfile(member) as stream:
                return json.load(stream)
        if read_json('oci-layout').get('imageLayoutVersion') != '1.0.0':
            raise SandboxError('unsupported OCI layout')
        index = read_json('index.json')
        descriptors = [d for d in index.get('manifests', []) if d.get('annotations', {}).get('org.opencontainers.image.ref.name') == image]
        if len(descriptors) != 1:
            raise SandboxError('OCI archive must name the exact selected sandbox image')
        def blob(descriptor):
            digest = descriptor.get('digest', '')
            if not re.fullmatch(r'sha256:[a-f0-9]{64}', digest):
                raise SandboxError('invalid OCI descriptor digest')
            name = 'blobs/sha256/' + digest[7:]
            member = bundle.getmember(name)
            if not member.isfile() or member.size != descriptor.get('size') or member.size > MAX_ARCHIVE:
                raise SandboxError('OCI descriptor size mismatch')
            with bundle.extractfile(member) as stream:
                data = stream.read()
            if hashlib.sha256(data).hexdigest() != digest[7:]:
                raise SandboxError('OCI descriptor digest mismatch')
            return data
        def manifest(descriptor, depth=0):
            if depth > 4:
                raise SandboxError('OCI index nesting exceeds limit')
            value = json.loads(blob(descriptor))
            if 'manifests' in value:
                matching = [d for d in value['manifests'] if d.get('platform', {}).get('os') == 'linux' and d.get('platform', {}).get('architecture') == architecture]
                if len(matching) != 1:
                    raise SandboxError('OCI archive lacks a unique worker platform')
                return manifest(matching[0], depth+1)
            config = json.loads(blob(value['config']))
            if config.get('os') != 'linux' or config.get('architecture') != architecture:
                raise SandboxError('sandbox image does not match worker Linux architecture')
            for layer in value.get('layers', []):
                blob(layer)
        manifest(descriptors[0])


def sandbox_key(document):
    plugins = document.get('plugins', {})
    if 'io.containerd.cri.v1.images' in plugins:
        return ('plugins', 'io.containerd.cri.v1.images', 'pinned_images', 'sandbox')
    if 'io.containerd.grpc.v1.cri' in plugins:
        return ('plugins', 'io.containerd.grpc.v1.cri', 'sandbox_image')
    raise SandboxError('containerd has no supported CRI image configuration')


def get(document, path):
    for key in path:
        document = document[key]
    return document


def replace_setting(source, path, image):
    lines = source.splitlines(keepends=True)
    section, matching, replaced = (), False, False
    result = []
    for line in lines:
        if line.lstrip().startswith('['):
            if matching and not replaced:
                result.append(path[-1] + ' = ' + json.dumps(image) + '\n')
                replaced = True
            try:
                node = tomllib.loads(line + '\n__dante_probe__ = true\n')
                keys = []
                while '__dante_probe__' not in node:
                    if len(node) != 1:
                        raise ValueError('ambiguous section')
                    key, node = next(iter(node.items()))
                    keys.append(key)
                section = tuple(keys)
            except (ValueError, TypeError):
                raise SandboxError('unsupported containerd TOML section')
            matching = section == path[:-1]
        if matching and re.match(r'\s*' + re.escape(path[-1]) + r'\s*=', line):
            if replaced:
                raise SandboxError('duplicate sandbox setting')
            result.append(path[-1] + ' = ' + json.dumps(image) + '\n')
            replaced = True
        else:
            result.append(line)
    if not replaced:
        if not matching:
            result.append('\n[' + '.'.join(json.dumps(key) for key in path[:-1]) + ']\n')
        result.append(path[-1] + ' = ' + json.dumps(image) + '\n')
    updated = ''.join(result)
    before, after = tomllib.loads(source), tomllib.loads(updated)
    expected = copy.deepcopy(before)
    cursor = expected
    for key in path[:-1]:
        cursor = cursor.setdefault(key, {})
    cursor[path[-1]] = image
    if after != expected:
        raise SandboxError('sandbox configuration changed unrelated containerd settings')
    return updated


def dump_config(filename):
    return tomllib.loads(command(['containerd', '--config', str(filename), 'config', 'dump']).decode())


def inspect_image(image):
    deadline = time.monotonic() + 30
    while True:
        try:
            result = json.loads(command(['crictl', '--runtime-endpoint', CRI_ENDPOINT, 'inspecti', image]))
            break
        except SandboxError:
            if time.monotonic() >= deadline:
                raise
            time.sleep(1)
    status = result.get('status', {})
    if image not in status.get('repoTags', []) + status.get('repoDigests', []):
        raise SandboxError('CRI did not resolve the exact imported sandbox image')


def configure_worker(config, archive):
    info = CONFIG_PATH.lstat()
    if not stat.S_ISREG(info.st_mode):
        raise SandboxError('containerd configuration must be a regular file')
    original = CONFIG_PATH.read_bytes()
    effective = dump_config(CONFIG_PATH)
    path = sandbox_key(effective)
    changed = get(effective, path) != config['image']
    if changed and KUBELET_CONFIG.exists():
        raise SandboxError('refusing to change sandbox image on an already joined worker')
    # ctr import verifies descriptor digests; CRI inspection verifies the selected
    # reference is usable by kubelet, rather than merely present as an OCI blob.
    command(['ctr', '--namespace', 'k8s.io', 'images', 'import', '--all-platforms', str(archive)])
    inspect_image(config['image'])
    if not changed:
        return
    updated = replace_setting(original.decode(), path, config['image']).encode()
    with tempfile.NamedTemporaryFile(dir=CONFIG_PATH.parent, prefix='.dante-sandbox-', suffix='.toml', delete=False) as stream:
        candidate = Path(stream.name)
        try:
            stream.write(updated)
            stream.flush()
            os.fsync(stream.fileno())
            os.fchmod(stream.fileno(), stat.S_IMODE(info.st_mode))
            os.fchown(stream.fileno(), info.st_uid, info.st_gid)
            expected = copy.deepcopy(effective)
            cursor = expected
            for key in path[:-1]:
                cursor = cursor[key]
            cursor[path[-1]] = config['image']
            if dump_config(candidate) != expected:
                raise SandboxError('effective containerd configuration changed beyond sandbox image')
            if CONFIG_PATH.is_symlink() or CONFIG_PATH.read_bytes() != original:
                raise SandboxError('containerd configuration changed during sandbox preparation')
            os.replace(candidate, CONFIG_PATH)
        finally:
            candidate.unlink(missing_ok=True)
    try:
        command(['systemctl', 'restart', 'containerd'])
        if get(dump_config(CONFIG_PATH), path) != config['image']:
            raise SandboxError('containerd did not retain the selected sandbox image')
        inspect_image(config['image'])
    except Exception:
        # Restore the previous config if activation fails; never proceed to join.
        if CONFIG_PATH.is_symlink() or CONFIG_PATH.read_bytes() != updated:
            raise SandboxError('containerd configuration changed concurrently during activation')
        with tempfile.NamedTemporaryFile(dir=CONFIG_PATH.parent, prefix='.dante-sandbox-rollback-', delete=False) as stream:
            rollback = Path(stream.name)
            stream.write(original)
            stream.flush()
            os.fsync(stream.fileno())
            os.fchmod(stream.fileno(), stat.S_IMODE(info.st_mode))
            os.fchown(stream.fileno(), info.st_uid, info.st_gid)
        os.replace(rollback, CONFIG_PATH)
        command(['systemctl', 'restart', 'containerd'])
        raise


def run(config, verify_only=False):
    if not verify_only:
        actual = {'aarch64': 'arm64', 'arm64': 'arm64', 'x86_64': 'amd64', 'amd64': 'amd64'}.get(platform.machine())
        if actual != config['architecture']:
            raise SandboxError('configured sandbox architecture does not match this worker')
    with tempfile.TemporaryDirectory(prefix='dante-sandbox-') as directory:
        archive = Path(directory) / 'pause.oci.tar'
        download(config, archive)
        verify_archive(archive, config['image'], config['architecture'])
        if not verify_only:
            if os.geteuid() != 0:
                raise SandboxError('sandbox preparation requires root')
            with LOCK_PATH.open('a') as lock:
                fcntl.flock(lock, fcntl.LOCK_EX)
                configure_worker(config, archive)
    print('sandbox OCI archive verified' if verify_only else 'sandbox image imported and configured before worker join')


if __name__ == '__main__':
    try:
        configuration = json.loads(base64.b64decode(sys.argv[1], validate=True))
        run(configuration, verify_only=len(sys.argv) == 3 and sys.argv[2] == '--verify-only')
    except (SandboxError, OSError, ValueError, KeyError, TypeError, subprocess.TimeoutExpired, tarfile.TarError) as error:
        message = str(error) if isinstance(error, SandboxError) else type(error).__name__
        raise SystemExit('sandbox image preparation failed: ' + message)
