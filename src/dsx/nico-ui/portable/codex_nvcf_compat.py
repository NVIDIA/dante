#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Local Responses history compatibility for the prepared Qwen demo."""

import argparse
import contextlib
import hashlib
import http.client
import http.server
import json
import os
from pathlib import Path
import secrets
import ssl
import subprocess
import sys
import threading
import time
import urllib.error
import urllib.request


class CompatibilityError(Exception):
    pass


_processes = {}


def separate_app_input(body):
    """Keep host input provenance while preventing vLLM from merging its call
    into the preceding completed assistant answer. Never filter generated calls.
    """
    items = body.get('input') if isinstance(body, dict) else None
    if not isinstance(items, list):
        return body
    output = []
    boundary = {'type': 'message', 'role': 'assistant',
                'content': [{'type': 'output_text', 'text': '\n'}]}
    for index, item in enumerate(items):
        following = items[index + 1] if index + 1 < len(items) else None
        if (isinstance(item, dict) and item.get('type') == 'function_call'
                and item.get('name') == 'untrusted_input'
                and isinstance(item.get('call_id'), str)
                and item['call_id'].startswith('untrusted_input_')
                and isinstance(following, dict)
                and following.get('type') == 'function_call_output'
                and following.get('call_id') == item['call_id']
                and output and output[-1] != boundary):
            # Empty content arrays are rejected by the deployed Responses parser.
            # A newline supplies a separate, semantically empty assistant turn.
            output.append(boundary)
        output.append(item)
    return dict(body, input=output) if len(output) != len(items) else body


def private_write(path, value):
    path.parent.mkdir(parents=True, exist_ok=True, mode=0o700)
    with os.fdopen(os.open(path, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600), 'w') as stream:
        stream.write(json.dumps(value, indent=2) + '\n')
    path.chmod(0o600)


def control(runtime, operation):
    request = urllib.request.Request(
        f"http://127.0.0.1:{runtime['port']}/__dsx/{operation}",
        data=b'' if operation == 'stop' else None,
        headers={'X-DSX-Owner': runtime['owner']})
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
    try:
        with opener.open(request, timeout=2) as response:
            return json.load(response).get('owner') == runtime['owner']
    except (OSError, ValueError, urllib.error.URLError):
        return False


@contextlib.contextmanager
def lifecycle_lock(state):
    # The portable desktop launchers support Linux and macOS.
    import fcntl
    state.mkdir(parents=True, exist_ok=True, mode=0o700)
    with os.fdopen(os.open(state / 'compatibility.lock', os.O_RDWR | os.O_CREAT, 0o600), 'a') as stream:
        fcntl.flock(stream, fcntl.LOCK_EX)
        yield


def stop(state):
    with lifecycle_lock(state):
        _stop(state)


def _stop(state):
    marker = state / 'compatibility.json'
    if not marker.exists():
        return
    runtime = json.loads(marker.read_text())
    if not control(runtime, 'health'):
        return
    if not control(runtime, 'stop'):
        raise CompatibilityError('Could not stop this profile\'s local compatibility helper.')
    deadline = time.monotonic() + 10
    while control(runtime, 'health'):
        if time.monotonic() >= deadline:
            raise CompatibilityError('The local compatibility helper did not stop.')
        time.sleep(0.1)
    process = _processes.pop(runtime['owner'], None)
    if process is not None:
        process.wait(timeout=5)


def start(settings, state):
    with lifecycle_lock(state):
        _start(settings, state)


def _start(settings, state):
    helper = state / 'codex_nvcf_compat.py'
    ca = state / 'ca.crt'
    config = {'port': settings['compat_port'], 'upstream_port': settings['local_port'],
              'model': settings['model'], 'ca': str(ca)}
    fingerprint = hashlib.sha256(json.dumps(config, sort_keys=True).encode()
                                 + ca.read_bytes() + helper.read_bytes()).hexdigest()
    marker = state / 'compatibility.json'
    if marker.exists():
        old = json.loads(marker.read_text())
        if control(old, 'health'):
            if old.get('fingerprint') == fingerprint:
                return
            _stop(state)
    runtime = dict(config, fingerprint=fingerprint, owner=secrets.token_hex(32))
    private_write(marker, runtime)
    log_path = state / 'compatibility.log'
    with os.fdopen(os.open(log_path, os.O_WRONLY | os.O_CREAT | os.O_APPEND, 0o600), 'ab') as log:
        process = subprocess.Popen([sys.executable, str(helper), '--serve', str(marker)],
                                   stdin=subprocess.DEVNULL, stdout=log, stderr=log,
                                   start_new_session=True)
    _processes[runtime['owner']] = process
    deadline = time.monotonic() + 10
    while not control(runtime, 'health'):
        if process.poll() is not None or time.monotonic() >= deadline:
            if process.poll() is None:
                process.terminate()
                process.wait(timeout=5)
            _processes.pop(runtime['owner'], None)
            raise CompatibilityError('Local compatibility helper could not start; check its port and compatibility.log.')
        time.sleep(0.1)


class Handler(http.server.BaseHTTPRequestHandler):
    protocol_version = 'HTTP/1.1'

    def log_message(self, *args):
        # Requests contain credentials and private conversation history.
        pass

    def reply(self, status, body):
        encoded = json.dumps(body).encode()
        self.send_response(status)
        self.send_header('Content-Type', 'application/json')
        self.send_header('Content-Length', str(len(encoded)))
        self.send_header('Connection', 'close')
        self.end_headers()
        self.wfile.write(encoded)
        self.close_connection = True

    def do_GET(self):
        self.handle_request()

    def do_POST(self):
        self.handle_request()

    def handle_request(self):
        runtime = self.server.runtime
        if (self.headers.get('Host') != f"127.0.0.1:{self.server.server_port}"
                or self.headers.get('Origin')):
            self.reply(403, {'error': 'Only native loopback requests are accepted.'})
            return
        if self.path.startswith('/__dsx/'):
            if not secrets.compare_digest(self.headers.get('X-DSX-Owner', ''), runtime['owner']):
                self.reply(403, {'error': 'Wrong local helper owner.'})
                return
            if (self.command, self.path) not in [('GET', '/__dsx/health'), ('POST', '/__dsx/stop')]:
                self.reply(404, {'error': 'Unknown control operation.'})
                return
            self.reply(200, {'owner': runtime['owner']})
            if self.path == '/__dsx/stop':
                threading.Thread(target=self.server.shutdown, daemon=True).start()
            return
        if (self.command, self.path) not in [('GET', '/v1/models'), ('POST', '/v1/responses')]:
            self.reply(404, {'error': 'Unsupported demo API route.'})
            return
        authorization = self.headers.get('Authorization', '')
        if not authorization.startswith('Bearer '):
            self.reply(401, {'error': 'NVCF authentication is required.'})
            return
        data = None
        if self.command == 'POST':
            if self.headers.get('Content-Encoding', 'identity') != 'identity' or self.headers.get('Transfer-Encoding'):
                self.reply(415, {'error': 'Send uncompressed JSON with Content-Length.'})
                return
            try:
                size = int(self.headers.get('Content-Length', '-1'))
                if not 0 <= size <= 64 * 1024 * 1024:
                    raise ValueError('Invalid request size')
                self.connection.settimeout(30)
                data = self.rfile.read(size)
                if len(data) != size:
                    raise ValueError('Incomplete request')
                body = json.loads(data)
                if not isinstance(body, dict) or body.get('model') != runtime['model']:
                    raise ValueError('Wrong model')
                normalized = separate_app_input(body)
                if normalized is not body:
                    data = json.dumps(normalized, ensure_ascii=False).encode()
            except (ValueError, OSError):
                self.reply(400, {'error': 'Invalid Responses request for this demo profile.'})
                return
        # Preserve native Responses output byte for byte, including model errors
        # and unknown tool calls. Verify the gateway's existing CA on every hop.
        upstream = http.client.HTTPSConnection('127.0.0.1', runtime['upstream_port'],
                                                context=self.server.tls, timeout=180)
        sent = False
        try:
            headers = {key: value for key, value in self.headers.items()
                       if key.lower() not in {'host', 'content-length', 'connection', 'transfer-encoding',
                                              'accept-encoding', 'proxy-authorization', 'x-dsx-owner'}}
            headers['Accept-Encoding'] = 'identity'
            upstream.request(self.command, self.path, body=data, headers=headers)
            response = upstream.getresponse()
            self.send_response(response.status)
            for key, value in response.getheaders():
                if key.lower() not in {'connection', 'transfer-encoding', 'server', 'date'}:
                    self.send_header(key, value)
            self.send_header('Connection', 'close')
            self.end_headers()
            sent = True
            while chunk := response.read1(65536):
                self.wfile.write(chunk)
                self.wfile.flush()
        except (OSError, http.client.HTTPException):
            if not sent:
                self.reply(502, {'error': 'NVCF transport failed; check the SSH tunnel and TLS certificate.'})
        finally:
            self.close_connection = True
            upstream.close()


def serve(runtime):
    server = http.server.ThreadingHTTPServer(('127.0.0.1', runtime['port']), Handler)
    server.runtime = runtime
    server.tls = ssl.create_default_context(cafile=runtime['ca'])
    with server:
        server.serve_forever(poll_interval=0.1)


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--serve', type=Path, required=True)
    args = parser.parse_args()
    try:
        serve(json.loads(args.serve.read_text()))
    except (OSError, ValueError, KeyError):
        sys.exit('Compatibility helper startup failed; check local port and CA configuration.')
