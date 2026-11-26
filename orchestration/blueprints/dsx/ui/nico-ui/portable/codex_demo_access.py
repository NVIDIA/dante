#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Prepare demo-only permissions and verify service reads in the desktop sandbox."""

from collections.abc import MutableMapping
import hashlib
import json
import os
from pathlib import Path
import queue
import re
import subprocess
import sys
import threading
import time


class AccessError(Exception):
    pass


def configure(home, workspace):
    # Use a trusted, generated workspace layer instead of changing permissions
    # for the user's other projects or disabling filesystem isolation.
    sys.path.insert(0, str(Path(__file__).resolve().parent / 'vendor'))
    import tomlkit
    from tomlkit.exceptions import TOMLKitError
    from codex_nvcf import private_write

    def table(parent, key):
        value = parent.setdefault(key, tomlkit.table())
        if not isinstance(value, MutableMapping):
            raise AccessError('Invalid demo permissions table; configuration was not changed.')
        return value

    user_path = home / 'config.toml'
    project_path = workspace / '.codex/config.toml'
    originals = [p.read_text() if p.exists() else '' for p in (user_path, project_path)]
    try:
        user, project = [tomlkit.parse(value) for value in originals]
        table(table(user, 'projects'), str(workspace))['trust_level'] = 'trusted'
        project['sandbox_mode'] = 'workspace-write'
        table(project, 'sandbox_workspace_write')['network_access'] = True
        updated = [tomlkit.dumps(value) for value in (user, project)]
    except TOMLKitError as exc:
        raise AccessError('Invalid Codex TOML; demo permissions were not changed (contents withheld).') from exc
    for path, original, text in zip((user_path, project_path), originals, updated):
        if text != original:
            if original:
                private_write(path.with_name('config.before-demo-access.toml'), original)
            private_write(path, text)


def hq_control_path(env):
    root = str(Path(env['DSX_CODEX_NVCF_HOME']).expanduser().resolve())
    digest = hashlib.sha256(root.encode()).hexdigest()[:16]
    directory = Path.home() / '.cache/dsx-codex-ssh'
    directory.mkdir(parents=True, exist_ok=True, mode=0o700)
    return directory / ('hq-dsx-' + digest + '.sock')


def hq_tunnel(env, stop=False):
    # HQ transport belongs to the shared entry point: launch-codex.sh hq.env
    # must provide exactly the same service access as launch-hq.sh.
    if not env.get('DSX_CODEX_HQ_AUTH_CONFIG'):
        return
    from codex_nvcf import settings_from_env, private_write
    settings = settings_from_env(env)
    host = settings['ssh_host']
    unit = env.get('DSX_CODEX_HQ_SERVICE_UNIT', '').strip()
    if unit and not re.fullmatch(r'[A-Za-z0-9][A-Za-z0-9_.@-]*\.service', unit):
        raise AccessError('DSX_CODEX_HQ_SERVICE_UNIT must name one existing systemd user service.')
    if unit and not stop:
        for operation in ('start', 'is-active'):
            result = subprocess.run(['ssh', '-o', 'BatchMode=yes', '-o', 'ConnectTimeout=10',
                                     host, 'systemctl', '--user', operation, unit],
                                    capture_output=True, timeout=30)
            if result.returncode:
                raise AccessError(f'Station prerequisite {unit} could not {operation}. '
                                  'The organizer must install or repair this user service on the configured SSH host; no desktop was opened.')
    control = hq_control_path(env)
    identity_path = control.with_suffix('.json')
    ports = [(58388, 28388), (18931, 18815)] + [(port, port) for port in range(52210, 52219)]
    identity = {'host': host, 'ports': ports}
    ssh = ['ssh', '-o', 'BatchMode=yes', '-o', 'ConnectTimeout=10', '-S', str(control)]

    def operation(name):
        return subprocess.run([*ssh, '-O', name, host], capture_output=True, timeout=20)

    alive = operation('check').returncode == 0
    previous = json.loads(identity_path.read_text()) if identity_path.exists() else None
    # Compare JSON-normalized pairs; records from before ownership tracking are
    # replaced through this exact profile's control socket only.
    changed = previous != json.loads(json.dumps(identity))
    if alive and (stop or changed):
        if operation('exit').returncode:
            raise AccessError('Could not stop this demo profile’s DSX tunnel.')
        alive = False
    if stop or alive:
        return
    forwards = [arg for local, remote in ports for arg in ('-L', f'127.0.0.1:{local}:127.0.0.1:{remote}')]
    result = subprocess.run([*ssh, '-M', '-fNT', '-o', 'ControlPersist=no',
                             '-o', 'ExitOnForwardFailure=yes', '-o', 'ServerAliveInterval=30',
                             '-o', 'ServerAliveCountMax=3', *forwards, host],
                            capture_output=True, timeout=25)
    if result.returncode:
        raise AccessError('Could not open the HQ DSX tunnel. Check Station SSH access and local port conflicts; no desktop was opened.')
    private_write(identity_path, json.dumps(identity) + '\n')


def desktop_backend(app):
    candidates = ([app / 'Contents/Resources/codex'] if app.suffix == '.app'
                  else [app.parent / 'resources/codex'])
    for path in candidates:
        if path.is_file() and os.access(path, os.X_OK):
            return path
    raise AccessError('Cannot find this desktop’s bundled Codex backend. Set DSX_CODEX_APP to a supported desktop installation.')


class SandboxClient:
    """Use supported app-server commands without creating a conversation/model turn."""

    def __init__(self, executable, env, workspace):
        self.process = subprocess.Popen([str(executable), 'app-server', '--stdio'],
                                        cwd=workspace, env=env, stdin=subprocess.PIPE,
                                        stdout=subprocess.PIPE, stderr=subprocess.DEVNULL,
                                        text=True, bufsize=1)
        self.messages = queue.Queue()
        self.counter = 0
        threading.Thread(target=self._read, daemon=True).start()

    def _read(self):
        try:
            for line in self.process.stdout:
                self.messages.put(json.loads(line))
        except (OSError, ValueError):
            pass
        finally:
            self.messages.put(None)

    def send(self, message):
        self.process.stdin.write(json.dumps(message) + '\n')
        self.process.stdin.flush()

    def request(self, method, params, timeout=45):
        self.counter += 1
        self.send({'id': self.counter, 'method': method, 'params': params})
        deadline = time.monotonic() + timeout
        while True:
            try:
                message = self.messages.get(timeout=max(0, deadline - time.monotonic()))
            except queue.Empty as exc:
                raise AccessError('Codex sandbox preflight timed out; no desktop was opened.') from exc
            if message is None:
                raise AccessError('Codex sandbox preflight closed unexpectedly; check the desktop version and configuration.')
            if message.get('id') == self.counter:
                if 'error' in message:
                    raise AccessError('Codex rejected the sandbox preflight. Check desktop compatibility and policy settings (details withheld).')
                return message['result']

    def close(self):
        self.process.terminate()
        try:
            self.process.wait(timeout=5)
        except subprocess.TimeoutExpired:
            self.process.kill()
            self.process.wait()
        for stream in (self.process.stdin, self.process.stdout):
            stream.close()


def check(executable, env, workspace, cache, connection=None):
    client = SandboxClient(executable, env, workspace)
    try:
        client.request('initialize', {'clientInfo': {'name': 'dsx-demo-preflight', 'version': '1.0'},
                                      'capabilities': {'experimentalApi': True}})
        client.send({'method': 'initialized'})
        config = client.request('config/read', {'cwd': str(workspace), 'includeLayers': False})['config']
        if (config.get('sandbox_mode') != 'workspace-write' or
                not config.get('sandbox_workspace_write', {}).get('network_access')):
            raise AccessError('The demo workspace must allow network access with workspace-write isolation. Codex policy is blocking the demo; no desktop was opened.')
        command = [sys.executable, str(cache / 'scripts/dsx_demo.py'), '--check-access']
        if connection:
            command += ['--connection', connection]
        result = client.request('command/exec', {'command': command,
                                                 'cwd': str(workspace), 'timeoutMs': 120000,
                                                 'outputBytesCap': 512000}, timeout=135)
        try:
            report = json.loads(result['stdout'])
        except (ValueError, KeyError) as exc:
            raise AccessError('The sandboxed demo checks failed before returning a report. Check the saved connection and credential helper; no desktop was opened (output withheld).') from exc
        if result['exitCode'] or not report.get('complete'):
            failed = [check for check in report.get('checks', []) if not check.get('complete')]
            details = []
            for check in failed:
                errors = [item for item in check.get('coverage', []) if not item.get('complete')]
                for item in errors or [check]:
                    details.append(f"{check['topic']}: {item.get('source', 'nico')} {item.get('error', 'incomplete coverage')}")
            details = list(dict.fromkeys(details))
            raise AccessError('Demo question access failed inside the Codex sandbox: ' + '; '.join(details)
                              + '. Check the named services, credentials and each tunnel hop; no desktop was opened.')
        print(f"PASS: Codex workspace sandbox and all {len(report['checks'])} prepared questions, including NICo, LaunchLayer quotas and VMaaS reads.")
        return report
    finally:
        client.close()
