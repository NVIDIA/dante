#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Prepare verified DPU and host media for the NICo PXE image."""
import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
import tarfile
import tempfile


def digest(path):
    checksum = hashlib.sha256()
    with path.open('rb') as stream:
        for chunk in iter(lambda: stream.read(1024 * 1024), b''):
            checksum.update(chunk)
    return checksum.hexdigest()


def check(path, pin):
    actual = digest(path)
    if actual != pin['sha256']:
        raise ValueError(f'BFB checksum mismatch for {path}: {actual}')


def download(cache):
    pin = json.loads(Path(__file__).with_name('stock-bfb.json').read_text())
    cache.mkdir(parents=True, exist_ok=True)
    target = cache / pin['filename']
    if not target.is_file() or digest(target) != pin['sha256']:
        with tempfile.TemporaryDirectory(dir=cache) as work:
            candidate = Path(work) / 'download'
            subprocess.run(['curl', '-fsSL', '--retry', '3', '-o', str(candidate), pin['url']], check=True)
            check(candidate, pin)
            candidate.replace(target)
    return target


def metadata(directory, top, checksum):
    directory.mkdir(parents=True, exist_ok=True)
    (directory / 'top-hash').write_text('sha256:' + top + '\n')
    (directory / 'layer-sha256').write_text(checksum + '\n')


def host_layer(archive, directory):
    with tarfile.open(archive, 'r:gz') as bundle:
        manifest = bundle.getmember('manifest.json')
        if not manifest.isfile() or manifest.size > 4 * 1024 * 1024:
            raise ValueError('invalid vmctl export manifest')
        identity = json.load(bundle.extractfile(manifest))['topHash']
        if not re.fullmatch('sha256:[0-9a-f]{64}', identity):
            raise ValueError('invalid vmctl export top hash')
        top = identity[7:]
        name = f'layers/{top}/disk.qcow2'
        disk = bundle.getmember(name)
        if not disk.isfile() or disk.size == 0:
            raise ValueError('expected a regular flattened host disk')
        output = directory / name
        output.parent.mkdir(parents=True)
        with output.open('xb') as stream:
            shutil.copyfileobj(bundle.extractfile(disk), stream)
        metadata(directory, top, digest(output))


def publish(bfb, host=None, *, pin):
    check(bfb, pin)
    env = os.environ
    destination = Path(env['NICO_LOCAL_INSTALL_IMAGE_METADATA_ROOT'])
    destination.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(dir=destination) as work:
        root = Path(work)
        target = root / 'dpu-image'
        checksum = pin['sha256']
        disk = target / 'layers' / checksum / 'disk.bfb'
        disk.parent.mkdir(parents=True)
        shutil.copyfile(bfb, disk)
        check(disk, pin)
        metadata(target, checksum, checksum)
        host_layer(host, root / 'host-image')
        subprocess.run([env['NICO_LOCAL_OCI_APPEND'],
                        '--base-image', env['NICO_LOCAL_PXE_STATIC_ARTIFACT_IMAGE'],
                        '--target-image', env['NICO_LOCAL_PXE_ARTIFACT_IMAGE'],
                        '--architecture', env['NICO_LOCAL_IMAGE_ARCH'],
                        '--layer-dir', work], check=True)
        for role in ('dpu', 'host'):
            folder = root / (role + '-image')
            for name in ('top-hash', 'layer-sha256'):
                (destination / role).mkdir(exist_ok=True)
                (folder / name).replace(destination / role / name)


if __name__ == '__main__':
    print(download(Path(sys.argv[1])))
