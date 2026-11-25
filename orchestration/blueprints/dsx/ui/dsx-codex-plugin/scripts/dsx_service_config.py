# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Validation for optional DSX service connections; no network or credential reads."""

from pathlib import Path
import re
from urllib.parse import urlsplit

from nico_common import validate_url

SERVICES = frozenset(('compute-api', 'vpc', 'compute-provisioning', 'inventory',
                      'tenant-mgmt', 'settings', 'events', 'events-monitor', 'vm-images'))


def validate_auth(auth, allow_none=False):
    if not isinstance(auth, dict):
        raise ValueError('Authentication settings must be an object')
    if allow_none and auth == {'type': 'none'}:
        return
    if auth.get('type') == 'token_command':
        if set(auth) != {'type', 'command'}:
            raise ValueError('token_command accepts only type and command')
        cmd = auth['command']
        if not isinstance(cmd, list) or not cmd or not all(isinstance(v, str) and v for v in cmd) or not Path(cmd[0]).is_absolute():
            raise ValueError('Use an absolute trusted token helper with an argv list')
    elif auth.get('type') == 'kubernetes_client_credentials':
        required = {'type', 'kubectl', 'context', 'namespace', 'secret_name', 'secret_key', 'token_url', 'client_id'}
        if set(auth) != required or not all(isinstance(v, str) and v for v in auth.values()):
            raise ValueError('Kubernetes authentication requires exact context and secret references')
        if not Path(auth['kubectl']).is_absolute():
            raise ValueError('kubectl must be an absolute path')
        validate_url(auth['token_url'])
    else:
        raise ValueError('Use a renewable credential source; never save bearer tokens')


def validate_services(services):
    if not isinstance(services, dict) or not services or set(services) - SERVICES:
        raise ValueError('Services must be a nonempty map of supported DSX services')
    for profile in services.values():
        required = {'base_url', 'auth', 'scope'}
        if not isinstance(profile, dict) or not required <= set(profile) or set(profile) - required - {'org', 'ca_file'}:
            raise ValueError('Service requires base_url, auth, and scope')
        base = validate_url(profile['base_url'])
        validate_auth(profile['auth'], allow_none=True)
        if profile['auth']['type'] == 'none' and urlsplit(base).scheme != 'http':
            raise ValueError('Unauthenticated service access requires explicit HTTP loopback routing')
        if profile['scope'] not in ('deployment', 'tenant'):
            raise ValueError('Service scope must be deployment or tenant')
        org = profile.get('org')
        if org is not None and (not isinstance(org, str) or len(org) > 253 or not re.fullmatch(r'[a-z0-9](?:[a-z0-9.-]*[a-z0-9])?', org)):
            raise ValueError('Service organization must be a lowercase organization identifier')
        if profile['scope'] == 'tenant' and not org:
            raise ValueError('Tenant scope requires an organization')
        if 'ca_file' in profile and (not isinstance(profile['ca_file'], str) or not Path(profile['ca_file']).is_absolute()):
            raise ValueError('CA file must be an absolute path')


def service_summaries(services):
    return {name: {**{k: value[k] for k in ('base_url', 'scope', 'org') if k in value},
                   'auth_type': value['auth']['type']}
            for name, value in services.items()}
