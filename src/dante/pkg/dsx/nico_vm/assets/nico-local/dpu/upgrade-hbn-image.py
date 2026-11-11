#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Upgrade the packaged HBN component through containerd and static-pod reconciliation."""
import argparse
from datetime import datetime, timezone
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
import tempfile
import time


def output(*args):
    return subprocess.check_output(args, text=True).strip()


def digest(path):
    # hashlib.file_digest needs Python 3.11; Ubuntu 22.04 hosts run 3.10.
    checksum = hashlib.sha256()
    with path.open('rb') as stream:
        for block in iter(lambda: stream.read(1 << 20), b''):
            checksum.update(block)
    return checksum.hexdigest()


def replace(path, content, mode):
    fd, temporary = tempfile.mkstemp(prefix='.hbn-upgrade-', dir=path.parent)
    try:
        with os.fdopen(fd, 'wb') as stream:
            stream.write(content)
            stream.flush()
            os.fsync(stream.fileno())
        os.chmod(temporary, mode)
        os.replace(temporary, path)
    finally:
        Path(temporary).unlink(missing_ok=True)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--archive', type=Path, required=True)
    parser.add_argument('--archive-sha256', required=True)
    parser.add_argument('--image', required=True)
    parser.add_argument('--image-config-digest', required=True)
    parser.add_argument('--healthcheck', type=Path, required=True)
    parser.add_argument('--healthcheck-sha256', required=True)
    args = parser.parse_args()
    if os.geteuid() != 0:
        parser.error('Run as root on the DPU VM')
    if not re.fullmatch(r'localhost/nico-sim/doca_hbn:[A-Za-z0-9._-]+', args.image):
        parser.error('An explicit local HBN image tag is required')
    if not re.fullmatch(r'sha256:[0-9a-f]{64}', args.image_config_digest):
        parser.error('An image config digest is required')
    assert digest(args.archive) == args.archive_sha256, 'OCI archive checksum mismatch'
    assert digest(args.healthcheck) == args.healthcheck_sha256, 'Healthcheck checksum mismatch'
    template = Path('/opt/forge/doca_container_configs/configs/doca_hbn.yaml')
    active = Path('/etc/kubelet.d/doca_hbn.yaml')
    probe = Path('/usr/local/libexec/nico-shim-health')
    originals = {p: p.read_bytes() for p in (template, active, probe)}
    image_line = re.compile(rb'(?m)^(    - name: doca-hbn\n      image: )[^\n]+$')
    replacements = {}
    for path in (template, active):
        changed, count = image_line.subn(lambda m: m[1] + args.image.encode(), originals[path])
        assert count == 1, f'Expected one existing HBN container in {path}'
        replacements[path] = changed
    boot_id = Path('/proc/sys/kernel/random/boot_id').read_text().strip()
    started = datetime.now(timezone.utc)
    backup = Path('/var/lib/nico-hardware-shim/upgrades') / (started.strftime('%Y%m%dT%H%M%SZ') + '-' + args.image_config_digest[7:19])
    backup.mkdir(parents=True, mode=0o700)
    for path, content in originals.items():
        (backup / ('active-' if path == active else 'packaged-') / path.name).parent.mkdir(exist_ok=True)
        (backup / ('active-' if path == active else 'packaged-') / path.name).write_bytes(content)
    evidence = {'started_at': started.isoformat(), 'image': args.image,
                'image_config_digest': args.image_config_digest,
                'archive_sha256': args.archive_sha256, 'probe_sha256': args.healthcheck_sha256,
                'dpu_kernel_boot_id': boot_id, 'backup': str(backup), 'verified': False}
    record = backup / 'proof.json'
    record.write_text(json.dumps(evidence, indent=2) + '\n')
    subprocess.run(['ctr', '--namespace', 'k8s.io', 'images', 'import', str(args.archive)], check=True)
    image = json.loads(output('crictl', 'inspecti', args.image))['status']
    assert image['id'] == args.image_config_digest, 'Imported image identity mismatch'
    subprocess.run(['sync', '-f', '/var/lib/containerd'], check=True)
    replace(probe, args.healthcheck.read_bytes(), 0o755)
    replace(template, replacements[template], 0o644)
    replace(active, replacements[active], 0o644)
    deadline = time.monotonic() + 120
    while time.monotonic() < deadline:
        containers = json.loads(output('crictl', 'ps', '--name', 'doca-hbn', '-o', 'json'))['containers']
        for container in containers:
            status = json.loads(output('crictl', 'inspect', container['id']))['status']
            actual = json.loads(output('crictl', 'inspecti', status['imageRef']))['status']
            if actual['id'] != args.image_config_digest or status['state'] != 'CONTAINER_RUNNING':
                continue
            check = subprocess.run(['crictl', 'exec', container['id'], '/usr/local/bin/healthcheck.sh'], capture_output=True)
            if check.returncode:
                continue
            actual_sha = output('crictl', 'exec', container['id'], 'sha256sum', '/usr/local/bin/healthcheck.sh').split()[0]
            assert actual_sha == args.healthcheck_sha256, 'Running probe checksum mismatch'
            assert Path('/proc/sys/kernel/random/boot_id').read_text().strip() == boot_id, 'DPU rebooted during component update'
            evidence.update(verified=True, verified_at=datetime.now(timezone.utc).isoformat(),
                            container_id=container['id'], container_attempt=container['metadata']['attempt'],
                            complete_probe_exit=0)
            record.write_text(json.dumps(evidence, indent=2) + '\n')
            print(json.dumps(evidence))
            return
        time.sleep(2)
    raise RuntimeError(f'New HBN image did not become healthy; original files and evidence retained at {backup}')


if __name__ == '__main__':
    main()
