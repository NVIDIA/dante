#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Admit a tenant SSH key only when it matches an owned VM console fingerprint."""
import argparse
import base64
import fcntl
import hashlib
import ipaddress
import json
import os
from pathlib import Path
import re
import subprocess
import tempfile


def checked_key(scan, address, fingerprints):
    lines = [line for line in scan.splitlines() if line and not line.startswith('#')]
    if len(lines) != 1:
        raise ValueError('Expected exactly one tenant host key')
    host, kind, key = lines[0].split()
    if host != address or kind != 'ssh-ed25519':
        raise ValueError('Unexpected tenant host key identity')
    raw = base64.b64decode(key, validate=True)
    fingerprint = 'SHA256:' + base64.b64encode(hashlib.sha256(raw).digest()).decode().rstrip('=')
    if fingerprint not in fingerprints:
        raise ValueError('Tenant host key does not match the owned VM console')
    return lines[0], fingerprint


def admit_key(path, address, scan, fingerprints):
    line, fingerprint = checked_key(scan, address, fingerprints)
    path = Path(path)
    with path.with_name(path.name + '.lock').open('a') as lock:
        fcntl.flock(lock, fcntl.LOCK_EX)
        previous = path.read_text().splitlines() if path.exists() else []
        retained = [value for value in previous if value and value.split()[0] != address]
        with tempfile.NamedTemporaryFile(mode='w', dir=path.parent, delete=False) as tmp:
            staged = Path(tmp.name)
            tmp.write('\n'.join(retained + [line]) + '\n')
        try:
            staged.chmod(0o600)
            staged.replace(path)
        finally:
            staged.unlink(missing_ok=True)
    return fingerprint


def main():
    os.umask(0o077)
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('--config', required=True)
    p.add_argument('--address', required=True)
    p.add_argument('--console-fingerprint', action='append', required=True)
    args = p.parse_args()
    c = json.loads(Path(args.config).read_text())
    address = str(ipaddress.ip_address(args.address))
    if not any(ipaddress.ip_address(address) in ipaddress.ip_network(n) for n in c['allowed_cidrs']):
        raise ValueError('Address outside the configured tenant networks')
    if not all(re.fullmatch(r'SHA256:[A-Za-z0-9+/]{43}', f) for f in args.console_fingerprint):
        raise ValueError('Invalid console fingerprint')
    kube = [c['kubectl'], '--request-timeout=10s']
    if c.get('kubeconfig'):
        kube += ['--kubeconfig', c['kubeconfig']]
    pods = json.loads(subprocess.check_output(kube + ['-n', c['namespace'], 'get', 'pods',
                      '-l', c['router_selector'], '-o', 'json'], timeout=15))['items']
    pod = next(p for p in pods if p['status']['phase'] == 'Running' and not p['metadata'].get('deletionTimestamp'))
    cid = next(x['containerID'].split('://')[1] for x in pod['status']['containerStatuses'] if x['name'] == c['router_container'])
    tasks = subprocess.check_output(c['containerd_command'] + ['tasks', 'list'], text=True, timeout=15)
    pid = next(line.split()[1] for line in tasks.splitlines() if line.split() and line.split()[0] == cid)
    if not pid.isdecimal():
        raise ValueError('Invalid router PID')
    scan = subprocess.run(['nsenter', '-t', pid, '-n', 'ssh-keyscan', '-T', '8', '-t',
                           'ed25519', address], capture_output=True, text=True, timeout=15)
    if scan.returncode:
        raise RuntimeError('Tenant SSH host key is not reachable')
    fingerprint = admit_key(c['known_hosts_file'], address, scan.stdout, args.console_fingerprint)
    print(json.dumps({'address': address, 'fingerprint': fingerprint, 'verified_against': 'owned VM console'}))


if __name__ == '__main__':
    main()
