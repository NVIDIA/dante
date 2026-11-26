#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Prepare Codex -> NVCF connections and optional local Qwen compatibility."""

import argparse
from collections.abc import MutableMapping
import hashlib
import ipaddress
import json
import os
from pathlib import Path
import re
import shlex
import ssl
import subprocess
import sys
import urllib.error
import urllib.request


class NvcfError(Exception):
    pass


def private_write(path, content):
    path.parent.mkdir(parents=True, exist_ok=True, mode=0o700)
    with os.fdopen(os.open(path, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600), 'w') as stream:
        stream.write(content)
    path.chmod(0o600)


def settings_from_env(env):
    host = env.get('DSX_CODEX_NVCF_SSH_HOST', '').strip()
    state = env.get('DSX_CODEX_NVCF_REMOTE_STATE', '').strip()
    model = env.get('DSX_CODEX_NVCF_MODEL', '').strip()
    if not host or host.startswith('-') or re.search(r'\s', host):
        raise NvcfError('Set DSX_CODEX_NVCF_SSH_HOST to an existing SSH host or user@host.')
    if not state.startswith('/') or any(c in state for c in '\r\n\0'):
        raise NvcfError('Set DSX_CODEX_NVCF_REMOTE_STATE to the absolute deployment directory containing ca.crt and credentials.json.')
    if not model or any(ord(c) <= 32 for c in model):
        raise NvcfError('Set DSX_CODEX_NVCF_MODEL to the exact registered model ID.')
    try:
        port = int(env.get('DSX_CODEX_NVCF_LOCAL_PORT') or 18435)
        compat_port = int(env.get('DSX_CODEX_NVCF_COMPAT_PORT') or 18436)
        context = int(env.get('DSX_CODEX_NVCF_CONTEXT_WINDOW') or 65536)
    except ValueError as exc:
        raise NvcfError('NVCF local port and context window must be integers.') from exc
    if not 1024 <= port <= 65535 or context < 4096:
        raise NvcfError('NVCF local port must be 1024–65535 and context window at least 4096.')
    compat = env.get('DSX_CODEX_NVCF_HISTORY_COMPAT') or 'auto'
    if compat not in ('auto', '0', '1'):
        raise NvcfError('DSX_CODEX_NVCF_HISTORY_COMPAT must be auto, 0 or 1.')
    history_compat = compat == '1' or (compat == 'auto' and 'qwen' in model.lower())
    if history_compat and (not 1024 <= compat_port <= 65535 or compat_port == port):
        raise NvcfError('NVCF compatibility port must be 1024–65535 and differ from the SSH forwarding port.')
    namespace = env.get('DSX_CODEX_NVCF_NAMESPACE') or 'dante-nvcf-stack'
    service = env.get('DSX_CODEX_NVCF_SERVICE') or 'llm-api-gateway'
    service_port = env.get('DSX_CODEX_NVCF_SERVICE_PORT') or 'http'
    if any(not re.fullmatch(r'[a-z0-9](?:[a-z0-9.-]*[a-z0-9])?', v) for v in (namespace, service, service_port)):
        raise NvcfError('NVCF namespace, service and port name must be Kubernetes resource names.')
    kubectl = shlex.split(env.get('DSX_CODEX_NVCF_KUBECTL') or 'microk8s kubectl')
    if not kubectl or kubectl[0].startswith('-'):
        raise NvcfError('Set DSX_CODEX_NVCF_KUBECTL to a remote executable and optional arguments.')
    return {'version': 1, 'ssh_host': host, 'remote_state': state.rstrip('/'),
            'model': model, 'local_port': port, 'context_window': context,
            'history_compat': history_compat, 'compat_port': compat_port,
            'namespace': namespace, 'service': service, 'service_port': service_port, 'kubectl': kubectl,
            'display_name': env.get('DSX_CODEX_NVCF_DISPLAY_NAME') or model + ' via NVCF'}


def select_environment(env):
    selected = dict(env)
    backend = env.get('DSX_CODEX_BACKEND') or 'existing'
    if backend not in ('existing', 'nvcf'):
        raise NvcfError('DSX_CODEX_BACKEND must be existing or nvcf.')
    if backend == 'nvcf':
        settings_from_env(env)  # Validate before creating files or invoking Codex.
        root = Path(env.get('DSX_CODEX_NVCF_HOME') or
                    Path.home() / '.local/share/dsx-codex-plugin/desktop/nvcf-demo').expanduser().resolve()
        if root / 'codex' == (Path.home() / '.codex').resolve() or root == Path('/'):
            raise NvcfError('DSX_CODEX_NVCF_HOME must select a separate demo directory.')
        selected['CODEX_HOME'] = str(root / 'codex')
    return selected


def base_url(settings):
    return f"https://127.0.0.1:{settings['local_port']}/v1"


def client_base_url(settings):
    if settings.get('history_compat'):
        return f"http://127.0.0.1:{settings['compat_port']}/v1"
    return base_url(settings)


def update_configuration(original, settings, model_catalog, helper, connection):
    # Loaded only for configuration updates. The copied --auth helper remains
    # standalone and does not need vendor files in the installed profile.
    sys.path.insert(0, str(Path(__file__).resolve().parent / 'vendor'))
    import tomlkit
    from tomlkit.exceptions import TOMLKitError

    def table(parent, key):
        value = parent.setdefault(key, tomlkit.table())
        if not isinstance(value, MutableMapping):
            raise NvcfError(f'Codex config.toml requires {key} to be a table; existing files were not changed.')
        return value

    try:
        config = tomlkit.parse(original)
        config.update({'model': settings['model'], 'model_provider': 'nvcf',
                       'model_catalog_json': str(model_catalog),
                       'model_context_window': settings['context_window'],
                       'model_supports_reasoning_summaries': False})
        provider = table(table(config, 'model_providers'), 'nvcf')
        provider.update({'name': settings['display_name'], 'base_url': client_base_url(settings),
                         'wire_api': 'responses', 'supports_websockets': False})
        # This profile uses the managed credential command, not another auth
        # source left over from an earlier provider configuration.
        for key in ('env_key', 'experimental_bearer_token', 'requires_openai_auth'):
            provider.pop(key, None)
        table(provider, 'auth').update({'command': sys.executable,
                                       'args': [str(helper), '--auth', str(connection)],
                                       'timeout_ms': 30000, 'refresh_interval_ms': 0})
        updated = tomlkit.dumps(config)
        tomlkit.parse(updated)
        return updated
    except TOMLKitError as exc:
        # Parse errors can contain source values. Do not echo private config.
        raise NvcfError('Cannot safely update Codex config.toml; check its TOML syntax. '
                        'Existing files were not changed (contents withheld).') from exc


def configure(env):
    """Persist only public connection settings and credential-source references."""
    from codex_desktop import catalog
    settings = settings_from_env(env)
    home = Path(env['CODEX_HOME'])
    state = home / 'dsx-demo/nvcf'
    helper = state / 'codex_nvcf.py'
    model_catalog = state / 'models.json'
    config = home / 'config.toml'
    original = config.read_text() if config.exists() else ''
    updated = update_configuration(original, settings, model_catalog, helper, state / 'connection.json')
    # Validate the full update before touching even the helper/catalog files.
    source = Path(__file__).resolve()
    if source != helper.resolve():
        private_write(helper, source.read_text())
    compat_helper = state / 'codex_nvcf_compat.py'
    compat_source = source.with_name('codex_nvcf_compat.py')
    if compat_source != compat_helper.resolve():
        private_write(compat_helper, compat_source.read_text())
    private_write(state / 'connection.json', json.dumps(settings, indent=2) + '\n')
    private_write(model_catalog, catalog(settings))
    if updated != original:
        if original:
            private_write(config.with_name('config.before-nvcf.toml'), original)
        private_write(config, updated)
    return settings, state


def ssh(settings):
    return ['ssh', '-o', 'BatchMode=yes', '-o', 'ConnectTimeout=10']


def remote(settings, command):
    try:
        result = subprocess.run([*ssh(settings), settings['ssh_host'], shlex.join(command)],
                                capture_output=True, timeout=25)
    except (OSError, subprocess.TimeoutExpired) as exc:
        raise NvcfError('NVCF SSH command could not complete; check saved SSH access.') from exc
    if result.returncode:
        # Credential commands can include private output on either stream.
        raise NvcfError('NVCF SSH command failed; check SSH access and deployment paths (output withheld).')
    return result.stdout


def credential(settings):
    path = settings['remote_state'] + '/credentials.json'
    program = 'import json,pathlib; print(json.loads(pathlib.Path(' + repr(path) + ").read_text())['api_key'],end='')"
    key = remote(settings, ['python3', '-c', program]).decode()
    if not key or any(ord(c) <= 32 or ord(c) >= 127 for c in key):
        raise NvcfError('The NVCF credential source returned an invalid key (output withheld).')
    return key


def control_path(state):
    digest = hashlib.sha256(str(state.resolve()).encode()).hexdigest()[:16]
    directory = Path.home() / '.cache/dsx-codex-ssh'
    directory.mkdir(parents=True, exist_ok=True, mode=0o700)
    return directory / ('nvcf-' + digest + '.sock')


def control(settings, state, operation):
    return subprocess.run([*ssh(settings), '-S', str(control_path(state)), '-O', operation,
                           settings['ssh_host']], capture_output=True, timeout=20)


def connect(settings, state):
    service = json.loads(remote(settings, [*settings['kubectl'], '-n', settings['namespace'],
                                          'get', 'service', settings['service'], '-o', 'json']))
    try:
        address = str(ipaddress.ip_address(service['spec']['clusterIP']))
        ports = [p for p in service['spec']['ports'] if p.get('name') == settings['service_port']]
        # The chart calls its TLS-serving API port "http"; skip its cache ports.
        if len(ports) != 1 or ports[0].get('protocol', 'TCP') != 'TCP':
            raise ValueError('Ambiguous gateway port')
        port = int(ports[0]['port'])
        if not 1 <= port <= 65535:
            raise ValueError('Invalid gateway port')
    except (ValueError, KeyError, TypeError) as exc:
        raise NvcfError('NVCF gateway must have a ClusterIP and the configured named TCP service port.') from exc
    target = ('[' + address + ']' if ':' in address else address) + ':' + str(port)
    identity = {'host': settings['ssh_host'], 'target': target, 'local_port': settings['local_port']}
    target_file = state / 'tunnel.json'
    previous = json.loads(target_file.read_text()) if target_file.exists() else None
    if control(settings, state, 'check').returncode == 0 and identity != previous:
        if control(settings, state, 'exit').returncode:
            raise NvcfError('Could not replace this profile\'s stale NVCF SSH tunnel.')
    if control(settings, state, 'check').returncode:
        result = subprocess.run([*ssh(settings), '-S', str(control_path(state)), '-M', '-fNT',
                                 '-o', 'ControlPersist=no', '-o', 'ExitOnForwardFailure=yes',
                                 '-o', 'ServerAliveInterval=30', '-o', 'ServerAliveCountMax=3',
                                 '-L', f"127.0.0.1:{settings['local_port']}:{target}", settings['ssh_host']],
                                capture_output=True, timeout=25)
        if result.returncode:
            raise NvcfError('Could not open the NVCF tunnel; check SSH access and the configured local port.')
        private_write(target_file, json.dumps(identity) + '\n')
    ca = remote(settings, ['cat', settings['remote_state'] + '/ca.crt']).decode()
    ssl.create_default_context(cadata=ca)  # Reject invalid CA data before saving it.
    private_write(state / 'ca.crt', ca)


def validate_inference(stream):
    """Report safe terminal-state diagnostics without echoing model output."""
    try:
        events = [json.loads(line[6:]) for line in stream.splitlines() if line.startswith('data: {')]
    except ValueError as exc:
        raise NvcfError('Native NVCF Responses stream contained malformed event JSON.') from exc
    terminal = [event for event in events if isinstance(event, dict) and event.get('type') in
                ('response.completed', 'response.incomplete', 'response.failed')]
    if not terminal:
        raise NvcfError('Native NVCF Responses stream ended without a terminal response event.')
    response = terminal[-1].get('response')
    if not isinstance(response, dict):
        raise NvcfError('Native NVCF Responses terminal event has no response object.')
    if terminal[-1]['type'] != 'response.completed' or response.get('status') != 'completed':
        reason = response.get('incomplete_details')
        reason = reason.get('reason') if isinstance(reason, dict) else None
        detail = ' (max_output_tokens)' if reason == 'max_output_tokens' else ''
        raise NvcfError('Native NVCF Responses inference did not complete' + detail + '; response body withheld.')
    output = response.get('output')
    if not isinstance(output, list) or any(not isinstance(item, dict) for item in output):
        raise NvcfError('Native NVCF Responses completed with malformed output items.')
    if any(item.get('type') in ('function_call', 'custom_tool_call') for item in output):
        raise NvcfError('Native NVCF Responses generated an unexpected tool call during the text-only probe.')
    if any(not isinstance(item.get('content'), list) for item in output if item.get('type') == 'message'):
        raise NvcfError('Native NVCF Responses completed with malformed message content.')
    answer = ''.join(part.get('text', '') for item in output if item.get('type') == 'message'
                     for part in item.get('content', []) if isinstance(part, dict)
                     and part.get('type') == 'output_text' and isinstance(part.get('text'), str))
    if 'NVCF_CONNECTED' not in answer:
        raise NvcfError('Native NVCF Responses completed without the expected text; response body withheld.')


def check(settings, state, inference=False, through_compat=False):
    token = credential(settings)
    context = ssl.create_default_context(cafile=str(state / 'ca.crt'))
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}),
                                        urllib.request.HTTPSHandler(context=context))

    def request(path, body=None):
        endpoint = client_base_url(settings) if through_compat else base_url(settings)
        req = urllib.request.Request(endpoint + path,
                                     data=None if body is None else json.dumps(body).encode(),
                                     headers={'Authorization': 'Bearer ' + token, 'Content-Type': 'application/json'})
        try:
            with opener.open(req, timeout=120) as response:
                return response.read(4 * 1024 * 1024).decode()
        except urllib.error.HTTPError as exc:
            raise NvcfError(f'NVCF returned HTTP {exc.code} for {path}; response body withheld.') from exc
        except urllib.error.URLError as exc:
            raise NvcfError('Could not reach NVCF with verified TLS; check the tunnel and deployment CA/certificate.') from exc

    models = json.loads(request('/models'))
    if settings['model'] not in [entry.get('id') for entry in models.get('data', [])]:
        raise NvcfError('The configured model is not advertised by NVCF.')
    print('PASS: authenticated NVCF model discovery through the local helper.' if through_compat else
          'PASS: SSH transport, verified TLS, authenticated NVCF model discovery.')
    if inference:
        stream = request('/responses', {'model': settings['model'], 'input': 'Reply with NVCF_CONNECTED.',
                                       'stream': True, 'max_output_tokens': 256, 'reasoning': {'effort': 'low'}})
        validate_inference(stream)
        print('PASS: native streaming response through NVCF to the configured model.')
        print('This connectivity check does not establish support for every Codex tool or input type.')


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--auth', type=Path, required=True, help=argparse.SUPPRESS)
    args = parser.parse_args()
    try:
        sys.stdout.write(credential(json.loads(args.auth.read_text())))
    except (NvcfError, OSError, ValueError, KeyError) as exc:
        parser.exit(1, 'NVCF credential source failed (output withheld).\n')


if __name__ == '__main__':
    main()
