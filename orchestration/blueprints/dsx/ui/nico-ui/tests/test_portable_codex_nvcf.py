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

try:
    import tomllib
except ImportError:
    import tomli as tomllib


DSX = Path(__file__).resolve().parents[2]
spec = importlib.util.spec_from_file_location('codex_nvcf', DSX / 'nico-ui/portable/codex_nvcf.py')
nvcf = importlib.util.module_from_spec(spec)
spec.loader.exec_module(nvcf)


class NvcfTests(unittest.TestCase):
    def test_inference_probe_distinguishes_failures_without_echoing_content(self):
        def stream(kind, response):
            return 'data: ' + json.dumps({'type': kind, 'response': response}) + '\n\ndata: [DONE]\n'

        message = {'type': 'message', 'content': [{'type': 'output_text', 'text': 'NVCF_CONNECTED'}]}
        nvcf.validate_inference(stream('response.completed', {'status': 'completed', 'output': [message]}))
        cases = [
            ('data: [DONE]\n', 'without a terminal'),
            ('data: {invalid}\n', 'malformed event JSON'),
            (stream('response.incomplete', {'status': 'incomplete', 'output': [message],
                                           'incomplete_details': {'reason': 'max_output_tokens'}}), 'max_output_tokens'),
            (stream('response.failed', {'status': 'failed', 'error': {'message': 'PRIVATE_CANARY'}}), 'did not complete'),
            (stream('response.completed', {'status': 'completed', 'output': [
                {'type': 'message', 'content': [{'type': 'output_text', 'text': 'PRIVATE_CANARY'}]}]}), 'without the expected text'),
            (stream('response.completed', {'status': 'completed', 'output': [message,
                {'type': 'function_call', 'name': 'untrusted_input', 'arguments': 'PRIVATE_CANARY'}]}), 'unexpected tool call'),
            (stream('response.completed', {'status': 'completed', 'output': [
                {'type': 'message', 'content': None}]}), 'malformed message content'),
        ]
        for content, diagnostic in cases:
            with self.subTest(diagnostic=diagnostic), self.assertRaises(nvcf.NvcfError) as caught:
                nvcf.validate_inference(content)
            self.assertIn(diagnostic, str(caught.exception))
            self.assertNotIn('PRIVATE_CANARY', str(caught.exception))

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

    def test_qwen_compatibility_is_automatic_optional_and_local(self):
        settings = nvcf.settings_from_env(dict(self.env, DSX_CODEX_NVCF_MODEL='qwen3.8-27b'))
        self.assertTrue(settings['history_compat'])
        self.assertEqual(nvcf.client_base_url(settings), 'http://127.0.0.1:18436/v1')
        self.assertEqual(nvcf.base_url(settings), 'https://127.0.0.1:18435/v1')
        direct = nvcf.settings_from_env(dict(self.env, DSX_CODEX_NVCF_MODEL='qwen3.8-27b',
                                            DSX_CODEX_NVCF_HISTORY_COMPAT='0'))
        self.assertEqual(nvcf.client_base_url(direct), nvcf.base_url(direct))
        for updates in [{'DSX_CODEX_NVCF_HISTORY_COMPAT': 'invalid'},
                        {'DSX_CODEX_NVCF_HISTORY_COMPAT': '1', 'DSX_CODEX_NVCF_COMPAT_PORT': '18435'}]:
            with self.assertRaises(nvcf.NvcfError):
                nvcf.settings_from_env(dict(self.env, **updates))

    def test_configuration_updates_valid_toml_layouts_without_duplicate_settings(self):
        cases = (
            '  model = "old" # model comment\n'
            '  [model_providers.nvcf] # provider comment\n'
            'name = "Old provider"\n'
            '[model_providers.nvcf.auth] # auth comment\ncommand = "old-command"\n',
            '"model" = "old"\n'
            '[ "model_providers" . \'nvcf\' ] # quoted provider\nname = "Old provider"\n',
            'model = """old\nmultiline model"""\n'
            'model_providers.nvcf.name = "Old provider"\n'
            'model_providers.nvcf.auth.command = "old-command"\n',
            'model = "old"\n'
            'model_providers = { nvcf = { name = "Old provider", auth = { command = "old-command" } } }\n',
        )
        for original in cases:
            with self.subTest(original=original):
                tomllib.loads(original)  # These are valid user edits, not malformed input.
                updated = nvcf.update_configuration(original, self.settings, self.root / 'models.json',
                                                     self.root / 'helper.py', self.root / 'connection.json')
                parsed = tomllib.loads(updated)
                self.assertEqual(parsed['model'], 'demo-model')
                self.assertEqual(parsed['model_providers']['nvcf']['name'], 'demo-model via NVCF')
                self.assertEqual(parsed['model_providers']['nvcf']['auth']['command'], sys.executable)
                for comment in ('# model comment', '# provider comment', '# auth comment', '# quoted provider'):
                    if comment in original:
                        self.assertIn(comment, updated)
                self.assertEqual(updated, nvcf.update_configuration(
                    updated, self.settings, self.root / 'models.json',
                    self.root / 'helper.py', self.root / 'connection.json'))

    def test_configuration_preserves_unrelated_tables_comments_and_multiline_text(self):
        original = '''# Keep user instructions and settings.
developer_instructions = """Example configuration:
model = "do-not-rewrite-this-text"
[model_providers.nvcf]
name = "this is text, not a provider"
"""
[model_providers.nvcf] # deployment settings
name = "Old provider"
env_key = "OLD_API_KEY"
request_max_retries = 5
http_headers = { "X-Demo" = "station" }
[model_providers.other]
name = "Other provider"
[features]
apps = true # keep tools enabled
[plugins."demo@demo"]
enabled = true
'''
        before = tomllib.loads(original)
        updated = nvcf.update_configuration(original, self.settings, self.root / 'models.json',
                                             self.root / 'helper.py', self.root / 'connection.json')
        after = tomllib.loads(updated)
        for key in ('developer_instructions', 'features', 'plugins'):
            self.assertEqual(after[key], before[key])
        self.assertEqual(after['model_providers']['other'], before['model_providers']['other'])
        provider = after['model_providers']['nvcf']
        self.assertEqual(provider['request_max_retries'], 5)
        self.assertEqual(provider['http_headers'], {'X-Demo': 'station'})
        self.assertNotIn('env_key', provider)
        self.assertIn('# deployment settings', updated)
        self.assertIn('# keep tools enabled', updated)

    def test_invalid_configuration_leaves_all_existing_profile_files_untouched(self):
        env = nvcf.select_environment(self.env)
        home = Path(env['CODEX_HOME'])
        state = home / 'dsx-demo/nvcf'
        state.mkdir(parents=True)
        for name in ('codex_nvcf.py', 'connection.json', 'models.json'):
            (state / name).write_text('Keep existing ' + name)
        (home / 'config.before-nvcf.toml').write_text('Keep existing backup')
        for original in ('model = "secret-value"\nmodel = "duplicate"\n',
                         'model_providers = "secret-value"\n',
                         '[model_providers]\nnvcf = "secret-value"\n',
                         '[model_providers.nvcf]\nauth = "secret-value"\n'):
            with self.subTest(original=original):
                (home / 'config.toml').write_text(original)
                before = {p.relative_to(home): p.read_bytes() for p in home.rglob('*') if p.is_file()}
                with patch.object(sys, 'path', [str(DSX / 'dsx-codex-plugin/scripts'), *sys.path]):
                    with self.assertRaises(nvcf.NvcfError) as error:
                        nvcf.configure(env)
                self.assertNotIn('secret-value', str(error.exception))
                self.assertEqual(before, {p.relative_to(home): p.read_bytes() for p in home.rglob('*') if p.is_file()})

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
