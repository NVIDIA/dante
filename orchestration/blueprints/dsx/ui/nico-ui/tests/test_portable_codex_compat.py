# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Exercise history boundaries, real TLS forwarding and owned helper lifecycle."""

import copy
import http.client
import http.server
import importlib.util
import json
from pathlib import Path
import shutil
import socket
import ssl
import subprocess
import tempfile
import threading
import unittest


SCRIPT = Path(__file__).resolve().parents[1] / 'portable/codex_nvcf_compat.py'
SPEC = importlib.util.spec_from_file_location('compat', SCRIPT)
compat = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(compat)


def history():
    return {'model': 'qwen-test', 'stream': True, 'tools': [{'name': 'exec_command'}], 'input': [
        {'role': 'assistant', 'content': [{'type': 'output_text', 'text': 'Previous answer'}]},
        {'type': 'function_call', 'name': 'untrusted_input', 'call_id': 'untrusted_input_host', 'arguments': '{}'},
        {'type': 'function_call_output', 'call_id': 'untrusted_input_host', 'output': [
            {'type': 'input_text', 'text': '{"source":"visualization","text":"Next question"}'}]},
        {'role': 'user', 'content': 'Respond to the user input in the context of our conversation.'}]}


class HistoryTests(unittest.TestCase):
    def test_correction_preserves_every_item_and_is_idempotent(self):
        original = history()
        snapshot = copy.deepcopy(original)
        result = compat.separate_app_input(original)
        self.assertEqual(original, snapshot)
        self.assertEqual(result['input'][:1] + result['input'][2:], original['input'])
        self.assertEqual(result['input'][1]['content'], [{'type': 'output_text', 'text': '\n'}])
        self.assertEqual({k: v for k, v in result.items() if k != 'input'},
                         {k: v for k, v in original.items() if k != 'input'})
        self.assertIs(compat.separate_app_input(result), result)

    def test_generated_calls_unpaired_events_and_ordinary_requests_are_unchanged(self):
        cases = [{'model': 'qwen-test', 'input': 'Hello'}, {'input': []}]
        for name, call_id, paired in [('exec_command', 'untrusted_input_host', True),
                                      ('untrusted_input', 'call_model_generated', True),
                                      ('untrusted_input', 'untrusted_input_host', False)]:
            body = history()
            body['input'][1].update(name=name, call_id=call_id)
            body['input'][2]['call_id'] = call_id if paired else 'different'
            cases.append(body)
        for body in cases:
            with self.subTest(body=body):
                self.assertIs(compat.separate_app_input(body), body)


class ForwardingTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        if not shutil.which('openssl'):
            raise unittest.SkipTest('openssl is required for the local TLS fixture')
        cls.cert_dir = tempfile.TemporaryDirectory()
        cls.ca = Path(cls.cert_dir.name) / 'ca.crt'
        cls.key = Path(cls.cert_dir.name) / 'key.pem'
        subprocess.run(['openssl', 'req', '-x509', '-newkey', 'rsa:2048', '-nodes', '-days', '1',
                        '-subj', '/CN=127.0.0.1', '-addext', 'subjectAltName=IP:127.0.0.1',
                        '-keyout', str(cls.key), '-out', str(cls.ca)],
                       check=True, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        cls.other_ca = Path(cls.cert_dir.name) / 'other-ca.crt'
        subprocess.run(['openssl', 'req', '-x509', '-newkey', 'rsa:2048', '-nodes', '-days', '1',
                        '-subj', '/CN=Unrelated test CA', '-keyout', str(cls.key.with_name('other-key.pem')),
                        '-out', str(cls.other_ca)], check=True,
                       stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)

    @classmethod
    def tearDownClass(cls):
        cls.cert_dir.cleanup()

    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.state = Path(self.tmp.name)
        shutil.copyfile(SCRIPT, self.state / SCRIPT.name)
        shutil.copyfile(self.ca, self.state / 'ca.crt')
        self.received = []
        self.first_event = b'data: {"type":"response.output_text.delta","delta":"first"}\n\n'
        self.final_event = b'data: {"type":"response.completed","response":{"output":[{"type":"function_call","name":"untrusted_input"}]}}\n\n'
        self.release = threading.Event()
        self.addCleanup(self.release.set)
        test = self

        class Upstream(http.server.BaseHTTPRequestHandler):
            protocol_version = 'HTTP/1.1'

            def log_message(self, *args):
                pass

            def do_GET(self):
                self.send_response(200)
                data = b'{"data":[{"id":"qwen-test"}]}'
                self.send_header('Content-Length', str(len(data)))
                self.end_headers()
                self.wfile.write(data)

            def do_POST(self):
                raw = self.rfile.read(int(self.headers['Content-Length']))
                test.received.append((raw, self.headers['Authorization']))
                if self.headers.get('X-Test-Error'):
                    self.send_response(429)
                    self.send_header('Retry-After', '2')
                    self.send_header('Content-Length', '13')
                    self.end_headers()
                    self.wfile.write(b'backend error')
                    return
                self.send_response(200)
                self.send_header('Content-Type', 'text/event-stream')
                self.send_header('Connection', 'close')
                self.end_headers()
                self.wfile.write(test.first_event)
                self.wfile.flush()
                test.release.wait(5)
                self.wfile.write(test.final_event)
                self.close_connection = True

        self.upstream = http.server.ThreadingHTTPServer(('127.0.0.1', 0), Upstream)
        tls = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
        tls.load_cert_chain(self.ca, self.key)
        self.upstream.socket = tls.wrap_socket(self.upstream.socket, server_side=True)
        threading.Thread(target=self.upstream.serve_forever, daemon=True).start()
        self.addCleanup(self.upstream.server_close)
        self.addCleanup(self.upstream.shutdown)
        with socket.socket() as reserve:
            reserve.bind(('127.0.0.1', 0))
            port = reserve.getsockname()[1]
        self.settings = {'compat_port': port, 'local_port': self.upstream.server_port, 'model': 'qwen-test'}
        compat.start(self.settings, self.state)
        self.addCleanup(compat.stop, self.state)

    def request(self, body=None, path='/v1/responses', headers=None):
        connection = http.client.HTTPConnection('127.0.0.1', self.settings['compat_port'], timeout=2)
        self.addCleanup(connection.close)
        request_headers = {'Authorization': 'Bearer TEST_ONLY_NOT_A_REAL_CREDENTIAL', 'Content-Type': 'application/json'}
        request_headers.update(headers or {})
        connection.request('POST' if body is not None else 'GET', path, body=body, headers=request_headers)
        return connection.getresponse()

    def test_streaming_and_native_tool_errors_are_not_buffered_or_filtered(self):
        original = history()
        response = self.request(json.dumps(original).encode())
        self.assertEqual(response.status, 200)
        # The upstream is still waiting. This must arrive before its final event.
        self.assertEqual(response.read(len(self.first_event)), self.first_event)
        self.release.set()
        self.assertEqual(response.read(), self.final_event)
        raw, authorization = self.received[-1]
        self.assertEqual(json.loads(raw), compat.separate_app_input(original))
        self.assertEqual(authorization, 'Bearer TEST_ONLY_NOT_A_REAL_CREDENTIAL')
        log = (self.state / 'compatibility.log').read_text()
        self.assertNotIn('TEST_ONLY', log)
        self.assertNotIn('Previous answer', log)

    def test_ordinary_bytes_and_upstream_error_status_are_preserved(self):
        raw = b'{ "model": "qwen-test", "input": "ordinary request" }'
        response = self.request(raw, headers={'X-Test-Error': '1'})
        self.assertEqual((response.status, response.getheader('Retry-After'), response.read()),
                         (429, '2', b'backend error'))
        self.assertEqual(self.received[-1][0], raw)
        models = self.request(path='/v1/models')
        self.assertEqual(json.loads(models.read())['data'][0]['id'], 'qwen-test')

    def test_unknown_routes_browser_origins_wrong_models_and_bad_json_fail_closed(self):
        for path, body, headers, status in [('/elsewhere', b'{}', {}, 404),
                                          ('/v1/responses', b'{}', {'Origin': 'https://example.com'}, 403),
                                          ('/v1/responses', b'{"model":"other"}', {}, 400),
                                          ('/v1/responses', b'not json', {}, 400),
                                          ('/v1/responses', b'{}', {'Authorization': ''}, 401)]:
            response = self.request(body, path, headers)
            self.assertEqual(response.status, status)
            response.read()
        self.assertEqual(self.received, [])

    def test_lifecycle_reuses_owned_helper_and_replaces_changed_source(self):
        original = json.loads((self.state / 'compatibility.json').read_text())
        compat.start(self.settings, self.state)
        self.assertEqual(json.loads((self.state / 'compatibility.json').read_text()), original)
        self.assertFalse(compat.control(dict(original, owner='wrong-owner'), 'stop'))
        self.assertTrue(compat.control(original, 'health'))
        with (self.state / SCRIPT.name).open('a') as stream:
            stream.write('\n# Updated test copy\n')
        compat.start(self.settings, self.state)
        current = json.loads((self.state / 'compatibility.json').read_text())
        self.assertNotEqual(current['owner'], original['owner'])
        self.assertTrue(compat.control(current, 'health'))
        self.assertEqual((self.state / 'compatibility.json').stat().st_mode & 0o777, 0o600)

    def test_untrusted_gateway_certificate_is_rejected(self):
        # A different valid trust store must reject our self-signed gateway.
        shutil.copyfile(self.other_ca, self.state / 'ca.crt')
        compat.start(self.settings, self.state)
        response = self.request(path='/v1/models')
        self.assertEqual(response.status, 502)
        self.assertNotIn(b'TEST_ONLY', response.read())

    def test_busy_port_does_not_replace_another_service(self):
        with self.assertRaises(compat.CompatibilityError):
            compat.start(dict(self.settings, compat_port=self.upstream.server_port), self.state)
        connection = http.client.HTTPSConnection('127.0.0.1', self.upstream.server_port,
                                                 context=ssl.create_default_context(cafile=str(self.ca)), timeout=2)
        self.addCleanup(connection.close)
        connection.request('GET', '/v1/models')
        self.assertEqual(connection.getresponse().status, 200)


if __name__ == '__main__':
    unittest.main()
