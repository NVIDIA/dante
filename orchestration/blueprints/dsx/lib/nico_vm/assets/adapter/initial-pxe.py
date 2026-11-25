#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Fence one NICo-owned retry for a modeled host left in failed PXE firmware."""
import datetime
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
import uuid


def failed_firmware(log):
    text = re.sub(r'\x1b\[[0-9;?=]*[A-Za-z]', '', log).replace('\r', '')
    latest = text.rsplit('UEFI firmware', 1)[-1]
    return ('UEFI firmware' in text and text.rstrip().endswith('Shell>')
            and 'Could not retrieve NBP file size from HTTP server.' in latest)


def reserve(working, host, core_id, run=None):
    if not re.fullmatch(r'nico-local-dpf-host-[123]', host) or not core_id.strip():
        raise ValueError('initial PXE retry requires an exact modeled host and Core identity')
    runtime = working/'dpf/runtime'
    marker = runtime/'.dante-owned'
    if (working.is_symlink() or (working/'dpf').is_symlink() or runtime.is_symlink()
            or marker.is_symlink() or marker.read_text().strip() != str(runtime)
            or not (runtime/'stack-owned').is_file() or not (runtime/'provisioned').is_file()):
        raise ValueError('initial PXE retry requires owned, provisioned VM artifacts')
    vm = str(working/'bin/vm')
    if run is None:
        def run(*args):
            return subprocess.run(args, stdin=subprocess.DEVNULL, capture_output=True,
                                  text=True, check=True, timeout=30).stdout
    machines = json.loads(run(vm, '--state-dir', str(working/'state'), 'ps', '--format', 'json'))['machines']
    matches = [m for m in machines if m['name'] == host]
    if len(matches) != 1:
        raise ValueError('initial PXE retry has ambiguous VM ownership')
    machine = matches[0]
    vm_id = str(uuid.UUID(machine['id']))
    if machine.get('image') != 'nico-local-dpf/host':
        raise ValueError('initial PXE retry requires the modeled host image')
    log = run(vm, '--state-dir', str(working/'state'), 'logs', vm_id)
    if not failed_firmware(log):
        return False
    receipts = runtime/'host-pxe-retries'
    if receipts.is_symlink():
        raise ValueError('initial PXE retry receipt directory must not be a symlink')
    receipts.mkdir(mode=0o700, exist_ok=True)
    receipt = receipts/(vm_id+'.json')
    try:
        fd = os.open(receipt, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW, 0o600)
    except FileExistsError:
        # A previous submission may have succeeded even if its response was lost.
        # Never replay an uncertain power mutation on resume.
        return False
    with os.fdopen(fd, 'w') as output:
        json.dump({'vm_id': vm_id, 'host': host, 'core_machine_id': core_id,
                   'firmware_sha256': hashlib.sha256(log.encode()).hexdigest(),
                   'reserved_at': datetime.datetime.now(datetime.timezone.utc).isoformat()}, output)
        output.flush()
        os.fsync(output.fileno())
    directory = os.open(receipts, os.O_RDONLY | os.O_DIRECTORY)
    try:
        os.fsync(directory)
    finally:
        os.close(directory)
    return True


if __name__ == '__main__':
    reserved = reserve(Path(os.environ['DANTE_PXE_WORKING_DIRECTORY']),
                       os.environ['DANTE_PXE_HOST'], os.environ['DANTE_PXE_CORE_MACHINE_ID'])
    print('DANTE_INITIAL_PXE_RETRY=' + ('reserved' if reserved else 'skipped'))
