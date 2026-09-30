#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Manage this plugin's local connection registry. Never calls NICo."""
import argparse
from contextlib import nullcontext
import json
import re
import sys
from pathlib import Path

from nico_common import atomic_json, locked_file, registry_path, validate_url, presentation_settings
from dsx_service_config import service_summaries, validate_auth, validate_services


def load(path):
    if not path.exists():
        return {'version': 1, 'default': None, 'connections': {}}
    data = json.loads(path.read_text())
    if not isinstance(data, dict) or data.get('version') != 1 or not isinstance(data.get('connections'), dict):
        raise ValueError('Unsupported connection registry format')
    return data


def validate(profile):
    if not isinstance(profile, dict):
        raise ValueError('Connection profile must be a JSON object')
    allowed = {'rest', 'auth', 'mcp', 'sites', 'description', 'deployment', 'verification', 'services', 'presentation'}
    if set(profile) - allowed:
        raise ValueError('Unknown connection fields')
    presentation_settings(profile)
    if 'services' in profile:
        validate_services(profile['services'])
    if 'rest' in profile or 'auth' in profile:
        rest = profile.get('rest', {})
        if not isinstance(rest, dict) or set(rest) - {'base_url', 'org', 'api_name'} or not rest.get('org'):
            raise ValueError('REST settings require base_url and org; api_name is optional')
        validate_url(rest['base_url'])
        for field in ('org', 'api_name'):
            if not re.fullmatch(r'[A-Za-z0-9_-]+', rest.get(field, 'nico')):
                raise ValueError('Invalid organization or API name')
        validate_auth(profile.get('auth'))
    elif not profile.get('services') or profile.get('mcp'):
        raise ValueError('Configure NICo REST/auth or DSX services; MCP requires NICo')
    if profile.get('mcp'):
        if not isinstance(profile['mcp'], dict) or set(profile['mcp']) != {'url'}:
            raise ValueError('MCP settings accept only url')
        validate_url(profile['mcp']['url'])
    if 'sites' in profile and (not isinstance(profile['sites'], list) or not all(isinstance(v, str) for v in profile['sites'])):
        raise ValueError('sites must contain site ID strings')


save = atomic_json


def summary(name, profile, default, brief=False):
    result = {'name': name, 'default': name == default, 'rest': profile.get('rest'),
            'mcp': profile.get('mcp'), 'auth_type': profile.get('auth', {}).get('type'),
            'services': service_summaries(profile.get('services', {})),
            'sites': profile.get('sites', []), 'verification': profile.get('verification'),
            'presentation': presentation_settings(profile)}
    if brief:
        result.pop('verification', None)
    return result


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest='action', required=True)
    commands.add_parser('list', help='List saved connections; makes no network calls').add_argument(
        '--brief', action='store_true', help='Omit historical verification reports')
    for action in ('show', 'remove', 'use'):
        commands.add_parser(action).add_argument('name')
    for action in ('add', 'update'):
        c = commands.add_parser(action)
        c.add_argument('name')
        c.add_argument('--file', required=True, help='Nonsecret JSON profile; update replaces this named profile only')
    a = parser.parse_args()
    try:
        path = registry_path()
        # Read-only listing remains side-effect free; writers lock before loading.
        with nullcontext() if a.action in ('list', 'show') else locked_file(path):
            d = load(path)
            connections = d['connections']
            if a.action == 'list':
                print(json.dumps({'registry': str(path), 'connections': [summary(k, v, d.get('default'), a.brief) for k, v in connections.items()]}, indent=2))
                return
            if not re.fullmatch(r'[a-z0-9][a-z0-9_-]{0,63}', a.name):
                raise ValueError('Connection names use lowercase letters, digits, hyphens, underscores')
            if a.action != 'add' and a.name not in connections:
                raise ValueError('Connection does not exist')
            if a.action in ('add', 'update'):
                if a.action == 'add' and a.name in connections:
                    raise ValueError('Connection already exists; use update')
                p = json.loads(Path(a.file).read_text())
                validate(p)
                connections[a.name] = p
            elif a.action == 'show':
                print(json.dumps(summary(a.name, connections[a.name], d.get('default')), indent=2))
                return
            elif a.action == 'remove':
                del connections[a.name]
                if d.get('default') == a.name:
                    d['default'] = None
            elif a.action == 'use':
                d['default'] = a.name
            save(path, d)
            print(json.dumps({'action': a.action, 'connection': a.name, 'default': d.get('default'), 'scope': 'local plugin configuration only'}))
    except (ValueError, KeyError, OSError, TypeError):
        # Do not echo raw profile contents or exceptions containing credential data.
        print('Connection operation failed: check the name, profile schema, URLs, and registry permissions. No NICo request was made.', file=sys.stderr)
        sys.exit(1)


if __name__ == '__main__':
    main()
