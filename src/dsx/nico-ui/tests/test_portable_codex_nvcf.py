# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

import contextlib
import http.server
import importlib.util
import io
import json
import os
from pathlib import Path
import shlex
import shutil
import ssl
import subprocess
import sys
import tempfile
import threading
import unittest
from unittest.mock import patch
import uuid


DSX = Path(__file__).resolve().parents[2]
spec = importlib.util.spec_from_file_location('codex_nvcf', DSX / 'nico-ui/portable/codex_nvcf.py')
nvcf = importlib.util.module_from_spec(spec)
spec.loader.exec_module(nvcf)


class NvcfTests(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.root = Path(self.tmp.name)
        self.env = {'DSX_CODEX_BACKEND': 'nvcf', 'DSX_CODEX_NVCF_HOME': str(self.root),
                    'DSX_CODEX_NVCF_SSH_HOST': 'demo-station',
                    'DSX_CODEX_NVCF_REMOTE_STATE': '/var/tmp/demo deployment',
                    'DSX_CODEX_NVCF_MODEL': 'demo-model'}
        self.settings = nvcf.settings_from_env(self.env)

    def test_invalid_settings_fail_before_profile_creation(self):
        for key, value in [('DSX_CODEX_NVCF_SSH_HOST', '-oProxyCommand=anything'),
                           ('DSX_CODEX_NVCF_REMOTE_STATE', 'relative/path'),
                           ('DSX_CODEX_NVCF_LOCAL_PORT', '0'),
                           ('DSX_CODEX_NVCF_MODEL', 'two words'),
                           ('DSX_CODEX_NVCF_NAMESPACE', 'bad;namespace')]:
            with self.subTest(key=key), self.assertRaises(nvcf.NvcfError):
                nvcf.select_environment(dict(self.env, **{key: value}))
        self.assertEqual(list(self.root.iterdir()), [])
        existing = {'CODEX_HOME': '/existing/profile'}
        self.assertEqual(nvcf.select_environment(existing), existing)

    def test_configuration_is_idempotent_and_preserves_native_tools(self):
        try:
            import tomllib
        except ImportError:
            import tomli as tomllib
        env = nvcf.select_environment(self.env)
        home = Path(env['CODEX_HOME'])
        home.mkdir()
        original = 'approval_policy = "on-request"\n\n[features]\napps = true\n\n[plugins."demo@demo"]\nenabled = true\n'
        config = home / 'config.toml'
        config.write_text(original)
        with patch.object(sys, 'path', [str(DSX / 'dsx-codex-plugin/scripts'), *sys.path]):
            _, state = nvcf.configure(env)
            first = config.read_text()
            nvcf.configure(env)
        self.assertEqual(config.read_text(), first)
        self.assertEqual((home / 'config.before-nvcf.toml').read_text(), original)
        parsed = tomllib.loads(first)
        self.assertTrue(parsed['features']['apps'])
        self.assertTrue(parsed['plugins']['demo@demo']['enabled'])
        provider = parsed['model_providers']['nvcf']
        self.assertEqual(provider['wire_api'], 'responses')
        self.assertEqual(provider['base_url'], 'https://127.0.0.1:18435/v1')
        self.assertNotIn('env_key', provider)
        self.assertEqual(provider['auth']['args'], [str(state / 'codex_nvcf.py'), '--auth', str(state / 'connection.json')])
        for path in state.iterdir():
            self.assertEqual(path.stat().st_mode & 0o777, 0o600)

    def test_auth_uses_quoted_remote_command_and_redacts_errors(self):
        settings = dict(self.settings, remote_state="/var/tmp/a' $(not-a-command)")
        token = uuid.uuid4().hex
        with patch.object(nvcf.subprocess, 'run', return_value=subprocess.CompletedProcess([], 0, token.encode(), b'')) as run:
            self.assertEqual(nvcf.credential(settings), token)
        command = run.call_args.args[0]
        self.assertEqual(command[-2], 'demo-station')
        remote_args = shlex.split(command[-1])
        self.assertEqual(remote_args[:2], ['python3', '-c'])
        self.assertIn(repr(settings['remote_state'] + '/credentials.json'), remote_args[2])
        with patch.object(nvcf.subprocess, 'run', return_value=subprocess.CompletedProcess([], 1, token.encode(), token.encode())):
            with self.assertRaises(nvcf.NvcfError) as caught:
                nvcf.credential(settings)
        self.assertNotIn(token, str(caught.exception))

    def test_tunnel_replaces_only_its_own_changed_target(self):
        state = self.root / 'state'
        state.mkdir()
        (state / 'tunnel.json').write_text(json.dumps({'host': 'demo-station', 'target': '10.0.0.1:443', 'local_port': 18435}))
        service = json.dumps({'spec': {'clusterIP': '10.0.0.2', 'ports': [
            {'name': 'http', 'port': 8080, 'protocol': 'TCP'},
            {'name': 'olric', 'port': 3320, 'protocol': 'TCP'}]}}).encode()
        ok = subprocess.CompletedProcess([], 0)
        missing = subprocess.CompletedProcess([], 1)
        with patch.object(nvcf, 'remote', side_effect=[service, b'public-ca']), \
                patch.object(nvcf, 'control', side_effect=[ok, ok, missing]) as control, \
                patch.object(nvcf, 'control_path', return_value=self.root / 'profile.sock'), \
                patch.object(nvcf.ssl, 'create_default_context'), \
                patch.object(nvcf.subprocess, 'run', return_value=ok) as run:
            nvcf.connect(self.settings, state)
        self.assertEqual([call.args[2] for call in control.call_args_list], ['check', 'exit', 'check'])
        self.assertTrue(all(call.args[1] == state for call in control.call_args_list))
        self.assertIn('127.0.0.1:18435:10.0.0.2:8080', run.call_args.args[0])
        self.assertIn('ExitOnForwardFailure=yes', run.call_args.args[0])
        self.assertEqual(json.loads((state / 'tunnel.json').read_text())['target'], '10.0.0.2:8080')

    @unittest.skipUnless(shutil.which('openssl'), 'OpenSSL required for verified TLS integration')
    def test_check_verifies_tls_bearer_auth_and_native_stream(self):
        cert, key = self.root / 'ca.crt', self.root / 'server.key'
        subprocess.run(['openssl', 'req', '-x509', '-newkey', 'rsa:2048', '-nodes',
                        '-keyout', str(key), '-out', str(cert), '-days', '1', '-subj', '/CN=localhost',
                        '-addext', 'subjectAltName=IP:127.0.0.1'], check=True, capture_output=True)
        token = uuid.uuid4().hex
        requests = []

        class Handler(http.server.BaseHTTPRequestHandler):
            def log_message(self, *args):
                pass

            def do_GET(self):
                if self.headers.get('Authorization') != 'Bearer ' + token:
                    self.send_error(401)
                    return
                requests.append(self.path)
                self.send_response(200)
                self.end_headers()
                self.wfile.write(json.dumps({'data': [{'id': 'demo-model'}]}).encode())

            def do_POST(self):
                if self.headers.get('Authorization') != 'Bearer ' + token:
                    self.send_error(401)
                    return
                requests.append((self.path, json.loads(self.rfile.read(int(self.headers['Content-Length'])))))
                self.send_response(200)
                self.send_header('Content-Type', 'text/event-stream')
                self.end_headers()
                event = {'type': 'response.completed', 'response': {'status': 'completed', 'output': [
                    {'type': 'message', 'content': [{'type': 'output_text', 'text': 'NVCF_CONNECTED'}]}]}}
                self.wfile.write(('data: ' + json.dumps(event) + '\n\n').encode())

        server = http.server.ThreadingHTTPServer(('127.0.0.1', 0), Handler)
        context = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
        context.load_cert_chain(cert, key)
        server.socket = context.wrap_socket(server.socket, server_side=True)
        thread = threading.Thread(target=server.serve_forever, daemon=True)
        thread.start()
        self.addCleanup(server.server_close)
        self.addCleanup(server.shutdown)
        settings = dict(self.settings, local_port=server.server_port)
        with patch.object(nvcf, 'credential', return_value=token), contextlib.redirect_stdout(io.StringIO()):
            nvcf.check(settings, self.root, inference=True)
        self.assertEqual(requests[0], '/v1/models')
        self.assertEqual(requests[1][0], '/v1/responses')
        self.assertTrue(requests[1][1]['stream'])
        self.assertEqual(requests[1][1]['model'], 'demo-model')
        with patch.object(nvcf, 'credential', return_value=uuid.uuid4().hex), self.assertRaisesRegex(nvcf.NvcfError, 'HTTP 401'):
            nvcf.check(settings, self.root)
        # An untrusted issuer must fail, rather than silently falling back to insecure TLS.
        with patch.object(nvcf, 'credential', return_value=token), \
                patch.object(nvcf.ssl, 'create_default_context', return_value=ssl.create_default_context()), \
                self.assertRaisesRegex(nvcf.NvcfError, 'verified TLS'):
            nvcf.check(settings, self.root)


if __name__ == '__main__':
    unittest.main()
