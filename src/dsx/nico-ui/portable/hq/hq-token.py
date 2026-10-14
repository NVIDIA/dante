#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Renew a NICo bearer on the Station without copying its client secret locally."""

import json
from pathlib import Path
import shutil
import subprocess
import sys


def token(source):
    settings = json.loads(source.read_text())
    host = settings['ssh_host']
    if not host or host.startswith('-') or any(c.isspace() for c in host):
        raise ValueError('Invalid SSH host')
    remote = """import json, sys, yaml, urllib.request, urllib.parse
try:
    c = yaml.safe_load(open(AUTH_CONFIG))['global']['visualizer']['nico_ui']['development_auth']
    body = urllib.parse.urlencode({'grant_type': 'client_credentials',
                                  'client_id': c['client_id'],
                                  'client_secret': c['client_secret']}).encode()
    request = urllib.request.Request(TOKEN_URL, data=body,
                                     headers={'Content-Type': 'application/x-www-form-urlencoded'})
    with urllib.request.urlopen(request, timeout=15) as response:
        sys.stdout.write(json.load(response)['access_token'])
except Exception:
    sys.exit('Station credential renewal failed; details withheld.')
"""
    program = ('AUTH_CONFIG = ' + repr(settings['auth_config']) + '\n'
               'TOKEN_URL = ' + repr(settings['token_url']) + '\n' + remote)
    ssh = shutil.which('ssh')
    if not ssh:
        raise ValueError('OpenSSH is required')
    result = subprocess.run([ssh, '-o', 'BatchMode=yes', '-o', 'ConnectTimeout=10',
                             host, 'python3', '-'], input=program, text=True,
                            capture_output=True, timeout=25)
    value = result.stdout.strip()
    if result.returncode or not value or any(ord(c) <= 32 or ord(c) >= 127 for c in value):
        raise ValueError('Invalid credential response')
    return value


if __name__ == '__main__':
    try:
        if len(sys.argv) != 2:
            raise ValueError('Expected a credential-source reference')
        sys.stdout.write(token(Path(sys.argv[1])))
    except (ValueError, OSError, KeyError, subprocess.TimeoutExpired):
        sys.exit('Station credential renewal failed; details withheld.')
