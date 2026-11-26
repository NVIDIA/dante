#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Bind the supplied Station profile and credential references to this computer."""

import json
import os
from pathlib import Path
import sys


def prepare(root, env):
    if env.get('DSX_CODEX_BACKEND') != 'nvcf':
        raise ValueError('HQ setup requires a separate NVCF profile')
    sys.path.insert(0, str(root))
    sys.path.insert(0, str(root / 'codex-marketplace/plugins/dsx-codex-plugin/scripts'))
    from codex_nvcf import settings_from_env
    from nico_connections import validate
    from nico_common import atomic_json, validate_url

    settings = settings_from_env(env)
    auth_config = env.get('DSX_CODEX_HQ_AUTH_CONFIG', '')
    if not auth_config.startswith('/') or any(c in auth_config for c in '\r\n\0'):
        raise ValueError('Set DSX_CODEX_HQ_AUTH_CONFIG to the Station development-auth YAML path.')
    token_url = env.get('DSX_CODEX_HQ_TOKEN_URL', '')
    validate_url(token_url)
    profile = json.loads((root / 'hq-profile-template.json').read_text())
    auth_source = root / 'hq-auth-source.json'
    profile['auth'] = {'type': 'token_command', 'command': [
        sys.executable, str(root / 'hq-token.py'), str(auth_source)]}
    validate(profile)
    os.umask(0o077)
    atomic_json(auth_source, {'ssh_host': settings['ssh_host'],
                             'auth_config': auth_config, 'token_url': token_url})
    atomic_json(root / 'hq-connections.json',
                {'version': 1, 'default': 'station', 'connections': {'station': profile}})
    print('Prepared the HQ connection with local helper paths. No credentials copied.')


if __name__ == '__main__':
    try:
        prepare(Path(__file__).resolve().parent, os.environ)
    except (ValueError, OSError, KeyError):
        sys.exit('Could not prepare HQ settings; check hq.env and hq-profile-template.json (contents withheld).')
