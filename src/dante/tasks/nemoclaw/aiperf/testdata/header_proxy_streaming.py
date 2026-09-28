# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Exercise the generated production proxy against a gated streaming upstream."""

import ast
import http.client
import json
from pathlib import Path
import sys
import tempfile
import threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer


tree = ast.parse(Path(sys.argv[1]).read_text())
functions = {
    "slug", "expand_config_value", "normalize_headers",
    "target_request_body_overrides", "deep_merge_json_object",
    "diagnostic_text", "diagnostic_headers", "body_preview",
    "diagnostic_request_body", "diagnostic_request_json",
    "print_http_diagnostic", "free_loopback_port", "start_header_proxy",
}
constants = {
    "HTTP_BODY_PREVIEW_BYTES", "HTTP_DIAGNOSTIC_LOG_LIMIT",
    "UNREDACTED_DIAGNOSTICS", "SENSITIVE_HEADER_RE", "URL_SECRET_RE",
    "http_diagnostic_print_counts", "proxy_servers",
}
nodes = [
    node for node in tree.body
    if isinstance(node, (ast.Import, ast.ImportFrom))
    or isinstance(node, ast.FunctionDef) and node.name in functions
    or isinstance(node, ast.Assign)
    and any(isinstance(target, ast.Name) and target.id in constants for target in node.targets)
]
namespace = {"state_env": {}}
exec(compile(ast.Module(body=nodes, type_ignores=[]), "<production-proxy>", "exec"), namespace)
release_upstream = threading.Event()
upstream_completed = threading.Event()
received = []


class Upstream(BaseHTTPRequestHandler):
    def log_message(self, *_args):
        pass

    def do_POST(self):
        received.append({
            "body": json.loads(self.rfile.read(int(self.headers["Content-Length"]))),
            "authorization": self.headers.get("Authorization"),
            "agent": self.headers.get("x-openclaw-agent-id"),
        })
        self.send_response(200)
        self.send_header("Content-Type", "text/event-stream")
        self.send_header("Connection", "close")
        self.end_headers()
        self.wfile.write(b'data: {"fixture":"first"}\n\n')
        self.wfile.flush()
        release_upstream.wait(5)
        self.wfile.write(b'data: [DONE]\n\n')
        self.wfile.flush()
        upstream_completed.set()
        self.close_connection = True


upstream = ThreadingHTTPServer(("127.0.0.1", 0), Upstream)
threading.Thread(target=upstream.serve_forever, daemon=True).start()
connection = None
try:
    with tempfile.TemporaryDirectory() as directory:
        namespace.update(artifact_root=Path(directory), header_proxy_timeout_seconds=5)
        url = namespace["start_header_proxy"]({
            "name": "fixture",
            "base_url": f"http://127.0.0.1:{upstream.server_port}/v1",
            "headers": {"Authorization": "Bearer fixture-only", "x-openclaw-agent-id": "main"},
            "request_body_overrides": {"reasoning_effort": "none"},
        })
        from urllib.parse import urlsplit
        parsed = urlsplit(url)
        connection = http.client.HTTPConnection(parsed.hostname, parsed.port, timeout=2)
        connection.request("POST", "/v1/chat/completions", body=json.dumps({
            "messages": [], "reasoning_effort": None, "max_tokens": 128, "stream": True,
        }), headers={"Content-Type": "application/json"})
        response = connection.getresponse()
        assert response.status == 200
        assert response.readline() == b'data: {"fixture":"first"}\n'
        assert not upstream_completed.is_set(), "first event was buffered until upstream completion"
        assert received[0]["authorization"] == "Bearer fixture-only"
        assert received[0]["agent"] == "main"
        assert received[0]["body"]["reasoning_effort"] == "none"
        assert received[0]["body"]["max_tokens"] == 128
        assert received[0]["body"]["stream"] is True
        release_upstream.set()
        assert b"data: [DONE]" in response.read()
finally:
    release_upstream.set()
    if connection:
        connection.close()
    for server in namespace["proxy_servers"]:
        server.shutdown()
        server.server_close()
    upstream.shutdown()
    upstream.server_close()
