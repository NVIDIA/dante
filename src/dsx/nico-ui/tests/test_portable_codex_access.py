# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

import contextlib
import http.server
import io
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import threading
import unittest
from unittest.mock import patch
import uuid

DSX = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(DSX / 'nico-ui/portable'))
import codex_demo_access as access
sys.path.insert(0, str(DSX / 'nico-ui/portable/vendor'))
import tomlkit

BACKEND = Path('/usr/lib/chatgpt/resources/codex')
if sys.platform == 'darwin':
    BACKEND = Path('/Applications/Codex.app/Contents/Resources/codex')


class DemoAccessTests(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory(prefix='demo access ')
        self.addCleanup(self.tmp.cleanup)
        self.root = Path(self.tmp.name)
        self.home = self.root / 'codex'
        self.workspace = self.root / 'workspace'
        self.home.mkdir()
        self.workspace.mkdir()

    def test_network_is_scoped_to_workspace_and_repeat_setup_preserves_settings(self):
        config = self.home / 'config.toml'
        original = 'model = "keep"\napproval_policy = "on-request"\nsandbox_mode = "read-only"\n'
        config.write_text(original)
        access.configure(self.home, self.workspace)
        first = config.read_text()
        access.configure(self.home, self.workspace)
        self.assertEqual(config.read_text(), first)
        parsed = tomlkit.parse(first)
        self.assertEqual(parsed['sandbox_mode'], 'read-only')
        self.assertEqual(parsed['approval_policy'], 'on-request')
        self.assertNotIn('sandbox_workspace_write', parsed)
        self.assertEqual(parsed['projects'][str(self.workspace)]['trust_level'], 'trusted')
        project = tomlkit.parse((self.workspace / '.codex/config.toml').read_text())
        self.assertEqual(project['sandbox_mode'], 'workspace-write')
        self.assertTrue(project['sandbox_workspace_write']['network_access'])
        self.assertEqual((self.home / 'config.before-demo-access.toml').read_text(), original)

    def test_invalid_project_config_does_not_mutate_user_config_or_leak_contents(self):
        config = self.home / 'config.toml'
        config.write_text('model = "keep"\n')
        project = self.workspace / '.codex/config.toml'
        project.parent.mkdir()
        for text in ('value = "private-text"\nvalue = "duplicate"', 'sandbox_workspace_write = "private-text"'):
            project.write_text(text)
            with self.assertRaises(access.AccessError) as caught:
                access.configure(self.home, self.workspace)
            self.assertNotIn('private-text', str(caught.exception))
            self.assertEqual(config.read_text(), 'model = "keep"\n')
            self.assertEqual(project.read_text(), text)

    def test_hq_tunnel_is_recreated_and_reused_with_owned_identity(self):
        env = {'DSX_CODEX_HQ_AUTH_CONFIG': '/demo.yaml', 'DSX_CODEX_NVCF_SSH_HOST': 'station',
               'DSX_CODEX_NVCF_REMOTE_STATE': '/nvcf', 'DSX_CODEX_NVCF_MODEL': 'qwen',
               'DSX_CODEX_NVCF_HOME': str(self.home)}
        control = self.root / 'tunnel.sock'
        ok, missing = subprocess.CompletedProcess([], 0), subprocess.CompletedProcess([], 1)
        with patch.object(access, 'hq_control_path', return_value=control), \
                patch.object(access.subprocess, 'run', side_effect=[missing, ok]) as run:
            access.hq_tunnel(env)
            self.assertIn('127.0.0.1:58388:127.0.0.1:28388', run.call_args.args[0])
            self.assertIn('ExitOnForwardFailure=yes', run.call_args.args[0])
        with patch.object(access, 'hq_control_path', return_value=control), \
                patch.object(access.subprocess, 'run', return_value=ok) as run:
            access.hq_tunnel(env)
            self.assertEqual(run.call_count, 1)
            access.hq_tunnel(env, stop=True)
            self.assertEqual(run.call_args.args[0][-2:], ['exit', 'station'])
        with patch.object(access, 'hq_control_path', return_value=control), \
                patch.object(access.subprocess, 'run', return_value=ok) as run:
            access.hq_tunnel(dict(env, DSX_CODEX_NVCF_SSH_HOST='replacement-station'))
            self.assertEqual(run.call_count, 3)
            self.assertEqual(run.call_args.args[0][-1], 'replacement-station')

    def test_hq_port_conflict_fails_without_claiming_tunnel_ready(self):
        env = {'DSX_CODEX_HQ_AUTH_CONFIG': '/demo.yaml', 'DSX_CODEX_NVCF_SSH_HOST': 'station',
               'DSX_CODEX_NVCF_REMOTE_STATE': '/nvcf', 'DSX_CODEX_NVCF_MODEL': 'qwen',
               'DSX_CODEX_NVCF_HOME': str(self.home)}
        control = self.root / 'tunnel.sock'
        with patch.object(access, 'hq_control_path', return_value=control), \
                patch.object(access.subprocess, 'run', return_value=subprocess.CompletedProcess([], 1)), \
                self.assertRaisesRegex(access.AccessError, 'port conflicts'):
            access.hq_tunnel(env)
        self.assertFalse(control.with_suffix('.json').exists())

    def test_hq_launch_starts_and_checks_configured_upstream_service_before_tunneling(self):
        env = {'DSX_CODEX_HQ_AUTH_CONFIG': '/demo.yaml', 'DSX_CODEX_NVCF_SSH_HOST': 'station',
               'DSX_CODEX_NVCF_REMOTE_STATE': '/nvcf', 'DSX_CODEX_NVCF_MODEL': 'qwen',
               'DSX_CODEX_NVCF_HOME': str(self.home), 'DSX_CODEX_HQ_SERVICE_UNIT': 'demo-hop.service'}
        ok, missing = subprocess.CompletedProcess([], 0), subprocess.CompletedProcess([], 1)
        with patch.object(access, 'hq_control_path', return_value=self.root / 'hop.sock'), \
                patch.object(access.subprocess, 'run', side_effect=[ok, ok, missing, ok]) as run:
            access.hq_tunnel(env)
        commands = [call.args[0] for call in run.call_args_list]
        self.assertEqual(commands[0][-4:], ['systemctl', '--user', 'start', 'demo-hop.service'])
        self.assertEqual(commands[1][-4:], ['systemctl', '--user', 'is-active', 'demo-hop.service'])
        self.assertIn('-L', commands[-1])
        with patch.object(access.subprocess, 'run', return_value=missing) as run, \
                self.assertRaisesRegex(access.AccessError, 'Station prerequisite demo-hop.service'):
            access.hq_tunnel(env)
        self.assertEqual(run.call_count, 1)
        with patch.object(access.subprocess, 'run') as run, self.assertRaisesRegex(access.AccessError, 'systemd user service'):
            access.hq_tunnel(dict(env, DSX_CODEX_HQ_SERVICE_UNIT='demo.service; other-command'))
        run.assert_not_called()

    @unittest.skipUnless(BACKEND.is_file(), 'Desktop bundled backend required for real sandbox check')
    def test_real_desktop_sandbox_acquires_credentials_and_reads_nico_then_rejects_regressions(self):
        token = uuid.uuid4().hex
        reads = []
        broken_services = set()
        class Handler(http.server.BaseHTTPRequestHandler):
            def log_message(self, *args):
                pass
            def do_GET(self):
                if self.path == '/token':
                    self.send_response(200); self.end_headers(); self.wfile.write(token.encode()); return
                service = self.path.startswith('/v1/')
                if not service and self.headers.get('Authorization') != 'Bearer ' + token:
                    self.send_error(401); return
                reads.append(self.path)
                if self.path in broken_services:
                    self.send_error(503); return
                self.send_response(200)
                self.send_header('X-Pagination', json.dumps({'total': 0, 'pageSize': 100, 'pageNumber': 1}))
                self.end_headers()
                body = {'/v1/tenants': {'data': []}, '/v1/virtual-instances': {'items': []},
                        '/v1/vm-images': {'entries': []}}.get(self.path, [])
                self.wfile.write(json.dumps(body).encode())
        server = http.server.ThreadingHTTPServer(('127.0.0.1', 0), Handler)
        threading.Thread(target=server.serve_forever, daemon=True).start()
        self.addCleanup(server.server_close); self.addCleanup(server.shutdown)
        url = f'http://127.0.0.1:{server.server_port}'
        helper = self.root / 'token.py'
        helper.write_text('import urllib.request\nprint(urllib.request.urlopen(' + repr(url + '/token') + ').read().decode())\n')
        registry = self.root / 'connections.json'
        profile = {'rest': {'base_url': url, 'org': 'test'},
                   'auth': {'type': 'token_command', 'command': [sys.executable, str(helper)]},
                   'services': {name: {'base_url': url, 'scope': 'deployment', 'auth': {'type': 'none'}}
                                for name in ('tenant-mgmt', 'compute-provisioning', 'vm-images', 'settings')}}
        registry.write_text(json.dumps({'version': 1, 'default': 'station', 'connections': {'station': profile}}))
        (self.home / 'config.toml').write_text('[shell_environment_policy.set]\nNICO_CONNECTIONS_FILE = ' + json.dumps(str(registry)) + '\n')
        access.configure(self.home, self.workspace)
        env = {**os.environ, 'CODEX_HOME': str(self.home)}
        env.pop('CODEX_PROFILE', None)
        with contextlib.redirect_stdout(io.StringIO()):
            report = access.check(BACKEND, env, self.workspace, DSX / 'dsx-codex-plugin', 'station')
        self.assertTrue(report['complete'])
        self.assertEqual(len(report['checks']), 10)
        self.assertTrue(any('/tenant/account' in path for path in reads))
        self.assertIn('/v1/virtual-instances', reads)
        self.assertIn('/v1/tenants', reads)
        broken_services.add('/v1/tenants')
        with self.assertRaisesRegex(access.AccessError, 'quotas: tenant-mgmt HTTP 503'):
            access.check(BACKEND, env, self.workspace, DSX / 'dsx-codex-plugin', 'station')
        broken_services.clear()
        helper.write_text('import sys\nsys.exit(1)\n')
        with self.assertRaisesRegex(access.AccessError, 'Credential source failed'):
            access.check(BACKEND, env, self.workspace, DSX / 'dsx-codex-plugin', 'station')
        project = self.workspace / '.codex/config.toml'
        project.write_text(project.read_text().replace('network_access = true', 'network_access = false'))
        with self.assertRaisesRegex(access.AccessError, 'policy is blocking'):
            access.check(BACKEND, env, self.workspace, DSX / 'dsx-codex-plugin', 'station')


if __name__ == '__main__':
    unittest.main()
