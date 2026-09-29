# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Native adapter tests use a persistent stdio process and local fake MCP only."""

import io
import json
import os
from pathlib import Path
import queue
import subprocess
import sys
import tempfile
import threading
import unittest
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from unittest import mock

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "scripts"))
import nico_mcp_adapter as adapter


RESOURCE = "11111111-1111-4111-8111-111111111111"
SCRIPT = Path(adapter.__file__).resolve()
CANARIES = ("fixture-registration-canary", "fixture-ipxe-canary", "fixture-userdata-canary")


class Upstream(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def do_POST(self):
        request = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        auth = self.headers.get("Authorization")
        self.server.requests.append((request, auth))
        method = request["method"]
        if method == "notifications/initialized":
            self.send_response(202)
            self.end_headers()
            return
        if method == "initialize":
            result = {"protocolVersion": "2025-03-26", "capabilities": {}, "serverInfo": {"name": "fixture", "version": "1"}}
        elif method == "tools/list":
            properties = {"org": {"type": "string"}, "api_name": {"type": "string"},
                          "token": {"type": "string"}, "base_url": {"type": "string"},
                          "pageNumber": {"type": "integer"}, "pageSize": {"type": "integer"}}
            result = {"tools": [{"name": name, "description": "Upstream fixture description", "inputSchema": {
                "type": "object", "properties": properties, "required": []}}
                for name in ("nico_get_all_site", "nico_get_all_operating_system", "nico_get_all_instance", "nico_create_site")]}
        elif method == "tools/call":
            args = request["params"]["arguments"]
            # This server's default deliberately differs from the saved target.
            org = args.get("org", "wrong-server-default")
            if self.server.mode == "auth-error":
                result = {"isError": True, "content": [{"type": "text", "text": "API error 401: " + CANARIES[0]}]}
            elif self.server.mode == "non-json":
                result = {"content": [{"type": "text", "text": "Unexpected upstream secret: " + CANARIES[0]}]}
            elif auth in self.server.used_tokens:
                result = {"isError": True, "content": [{"type": "text", "text": "API error 401: expired fixture bearer"}]}
            else:
                self.server.used_tokens.add(auth)
                data = [{"id": RESOURCE, "org": org, "registrationToken": CANARIES[0],
                         "ipxeScript": CANARIES[1], "userData": CANARIES[2], "echo": auth.removeprefix("Bearer ")}]
                result = {"content": [{"type": "text", "text": json.dumps(data)}]}
                if self.server.mode != "missing-pagination":
                    result["_meta"] = {"pagination": {"pageNumber": args.get("pageNumber", 1), "pageSize": 1, "total": 2}}
        else:
            result = {}
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.end_headers()
        self.wfile.write(json.dumps({"jsonrpc": "2.0", "id": request["id"], "result": result}).encode())


class PersistentAdapterTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.directory = Path(self.temp.name)
        self.count = self.directory / "auth-count"
        self.count.write_text("0")
        credential = self.directory / "credential.py"
        credential.write_text("from pathlib import Path\nimport sys\np=Path(sys.argv[1])\nn=int(p.read_text())+1\np.write_text(str(n))\nprint('fixture-private-bearer-'+str(n))\n")
        self.server = ThreadingHTTPServer(("127.0.0.1", 0), Upstream)
        self.server.requests, self.server.used_tokens, self.server.mode = [], set(), "normal"
        self.thread = threading.Thread(target=self.server.serve_forever, daemon=True)
        self.thread.start()
        self.addCleanup(self.close_server)
        base = "http://127.0.0.1:" + str(self.server.server_port)
        self.profile = {"rest": {"base_url": base, "org": "saved-org", "api_name": "nico"},
                        "mcp": {"url": base + "/mcp"},
                        "auth": {"type": "token_command", "command": [sys.executable, str(credential), str(self.count)]}}
        self.registry = self.directory / "registry.json"
        self.save_profile()
        self.binding = {"connection": "fixture", "registry": str(self.registry), "expected_mcp_url": base + "/mcp",
                        "expected_rest_base": base, "expected_org": "saved-org", "expected_api_name": "nico"}
        command = [sys.executable, str(SCRIPT)]
        for name, value in self.binding.items():
            command.extend(["--" + name.replace("_", "-"), value])
        self.process = subprocess.Popen(command, stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)
        self.addCleanup(self.close_process)
        self.output = queue.Queue()
        threading.Thread(target=lambda: [self.output.put(line) for line in self.process.stdout], daemon=True).start()
        self.next_id = 0
        result = self.rpc("initialize", {"protocolVersion": "2025-03-26", "clientInfo": {"name": "fixture", "version": "1"}, "capabilities": {}})
        self.assertEqual("2025-03-26", result["result"]["protocolVersion"])
        self.send({"jsonrpc": "2.0", "method": "notifications/initialized"})

    def close_process(self):
        if self.process.poll() is None:
            self.process.terminate()
            self.process.wait(timeout=5)
        self.process.stdin.close()
        self.process.stdout.close()
        self.process.stderr.close()

    def close_server(self):
        self.server.shutdown()
        self.server.server_close()
        self.thread.join(timeout=5)

    def save_profile(self):
        self.registry.write_text(json.dumps({"version": 1, "default": "fixture", "connections": {"fixture": self.profile}}))

    def send(self, value):
        self.process.stdin.write(json.dumps(value) + "\n")
        self.process.stdin.flush()

    def rpc(self, method, params=None):
        self.next_id += 1
        self.send({"jsonrpc": "2.0", "id": self.next_id, "method": method, "params": params or {}})
        result = json.loads(self.output.get(timeout=10))
        self.assertEqual(self.next_id, result["id"])
        return result

    def call(self, name="nico_get_all_site", arguments=None):
        return self.rpc("tools/call", {"name": name, "arguments": arguments or {}})["result"]

    def test_persistent_session_rotates_credentials_pins_target_and_redacts_all_tools(self):
        catalog = self.rpc("tools/list")["result"]["tools"]
        self.assertEqual(3, len(catalog))
        self.assertEqual({"pageNumber", "pageSize"}, set(catalog[0]["inputSchema"]["properties"]))
        self.assertEqual("Upstream fixture description", catalog[0]["description"])
        for name in ("nico_get_all_site", "nico_get_all_operating_system", "nico_get_all_instance"):
            result = self.call(name)
            self.assertNotIn("isError", result)
            raw = json.dumps(result)
            for secret in (*CANARIES, "fixture-private-bearer"):
                self.assertNotIn(secret, raw)
            data = json.loads(result["content"][0]["text"])
            self.assertEqual("saved-org", data[0]["org"])
            self.assertEqual("[REDACTED]", data[0]["registrationToken"])
            evidence = json.loads(result["content"][1]["text"])
            self.assertFalse(evidence["coverage"]["complete"])
            self.assertEqual(2, evidence["coverage"]["nextPage"])
            self.assertEqual({"pageNumber": 1, "pageSize": 1, "total": 2}, evidence["pagination"])
        self.assertEqual("4", self.count.read_text())
        calls = [(request, auth) for request, auth in self.server.requests if request["method"] == "tools/call"]
        self.assertEqual(3, len({auth for _, auth in calls}))
        self.assertTrue(all(request["params"]["arguments"]["api_name"] == "nico" for request, _ in calls))
        self.assertEqual("saved-org", evidence["observation"]["target"]["organization"])
        self.assertIn("credential-visible", evidence["observation"]["visibility"])

    def test_presentation_changes_are_reloaded_between_calls(self):
        self.call()
        self.profile["presentation"] = {"mode": "booth", "site_hardware": {RESOURCE: "simulated"},
                                        "ui_base_url": "http://ui.example.test/nico-ui/"}
        self.save_profile()
        result = self.call()
        observation = json.loads(result["content"][1]["text"])["observation"]
        self.assertEqual(self.profile["presentation"], observation["presentation"])
        self.assertIn("operator declaration", observation["hardwareBasis"])

    def test_upstream_auth_error_is_safe_and_next_call_gets_fresh_credentials(self):
        self.server.mode = "auth-error"
        failure = self.call()
        self.assertTrue(failure["isError"])
        self.assertNotIn(CANARIES[0], json.dumps(failure))
        self.assertIn("HTTP 401: authentication", failure["content"][0]["text"])
        self.server.mode = "normal"
        self.assertNotIn("isError", self.call())
        self.assertEqual("2", self.count.read_text())

    def test_credential_source_failure_is_private_and_repaired_source_is_reloaded(self):
        original = self.profile["auth"]
        failed = self.directory / "failed-credential.py"
        failed.write_text("import sys\nprint('fixture-auth-stdout-canary')\nprint('fixture-auth-stderr-canary',file=sys.stderr)\nsys.exit(1)\n")
        self.profile["auth"] = {"type": "token_command", "command": [sys.executable, str(failed)]}
        self.save_profile()
        failure = self.call()
        self.assertTrue(failure["isError"])
        self.assertNotIn("canary", json.dumps(failure))
        self.assertEqual([], self.server.requests)
        self.profile["auth"] = original
        self.save_profile()
        self.assertNotIn("isError", self.call())
        self.assertEqual("1", self.count.read_text())

    def test_binding_changes_fail_before_authentication_or_network(self):
        for section, field in (("rest", "org"), ("rest", "api_name"), ("rest", "base_url"), ("mcp", "url")):
            original = self.profile[section][field]
            self.profile[section][field] = original + ("/changed" if field in ("base_url", "url") else "-changed")
            self.save_profile()
            result = self.call()
            self.assertTrue(result["isError"])
            self.assertIn("registered MCP target", result["content"][0]["text"])
            self.profile[section][field] = original
        self.assertEqual("0", self.count.read_text())
        self.assertEqual([], self.server.requests)

    def test_overrides_and_unapproved_operations_never_reach_upstream(self):
        for key in ("org", "api_name", "token", "base_url", "Authorization"):
            self.assertTrue(self.call(arguments={key: "private-override-canary"})["isError"])
        self.assertTrue(self.call("nico_create_site")["isError"])
        self.assertEqual("0", self.count.read_text())
        self.assertEqual([], self.server.requests)

    def test_arbitrary_text_is_withheld_and_missing_pagination_is_unknown(self):
        self.server.mode = "non-json"
        result = self.call()
        self.assertTrue(result["isError"])
        self.assertNotIn(CANARIES[0], json.dumps(result))
        self.server.mode = "missing-pagination"
        result = self.call()
        evidence = json.loads(result["content"][1]["text"])
        self.assertIsNone(evidence["pagination"])
        self.assertFalse(evidence["coverage"]["complete"])
        self.assertIn("unknown", evidence["coverage"]["reason"])


class AdapterProtocolTests(unittest.TestCase):
    def result(self, data, pagination):
        return {"content": [{"type": "text", "text": json.dumps(data)}], "_meta": {"pagination": pagination}}

    def test_collection_completeness_requires_consistent_unique_first_page(self):
        cases = [([{"id": 1}], {"pageNumber": 1, "pageSize": 1, "total": 1}, True),
                 ([], {"pageNumber": 1, "pageSize": 1, "total": 0}, True),
                 ([{"id": 1}], {"pageNumber": 2, "pageSize": 1, "total": 2}, False),
                 ([{"id": 1}], {"pageNumber": 1, "pageSize": True, "total": 1}, False),
                 ([{"id": 1}, {"id": 1}], {"pageNumber": 1, "pageSize": 2, "total": 2}, False),
                 ([{"id": 1}], {"pageNumber": 1, "pageSize": 2, "total": 2}, False)]
        for data, pagination, complete in cases:
            with self.subTest(pagination=pagination, data=data):
                result = adapter.visible_result("nico_get_all_site", {}, self.result(data, pagination))
                self.assertEqual(complete, json.loads(result["content"][1]["text"])["coverage"]["complete"])
        result = adapter.visible_result("nico_get_all_site", {"pageNumber": 2}, self.result([{"id": 1}], {"pageNumber": 1, "pageSize": 1, "total": 1}))
        self.assertFalse(json.loads(result["content"][1]["text"])["coverage"]["complete"])

    def test_protocol_errors_never_echo_input_or_execute_notification(self):
        proxy = adapter.Adapter({})
        output = io.StringIO()
        incoming = io.BytesIO(b'{"secret":"private-input-canary"\n'
                             b'{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}\n'
                             b'{"jsonrpc":"2.0","method":"tools/call","params":{"name":"ignored"}}\n'
                             b'{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"x","arguments":{"n":NaN}}}\n'
                             b'{"jsonrpc":"2.0","id":3,"method":"unknown-private-input-canary"}\n')
        self.assertEqual(0, adapter.serve(proxy, incoming, output))
        self.assertNotIn("private-input-canary", output.getvalue())
        messages = [json.loads(line) for line in output.getvalue().splitlines()]
        self.assertEqual(4, len(messages))
        self.assertEqual(-32700, messages[0]["error"]["code"])
        self.assertEqual(-32601, messages[-1]["error"]["code"])

    def test_oversized_message_terminates_without_processing_trailing_bytes(self):
        output = io.StringIO()
        with mock.patch.object(adapter, "MAX_MESSAGE", 20):
            status = adapter.serve(adapter.Adapter({}), io.BytesIO(b'X' * 21 + b'\n{}\n'), output)
        self.assertEqual(1, status)
        self.assertEqual(1, len(output.getvalue().splitlines()))
        self.assertNotIn("XXX", output.getvalue())

    def test_binding_lookup_restores_ambient_registry(self):
        with mock.patch.dict(os.environ, {"NICO_CONNECTIONS_FILE": "/original"}), mock.patch.object(adapter.read, "load_connection", side_effect=adapter.read.ReadError("missing")):
            with self.assertRaises(adapter.read.ReadError):
                adapter.bound_profile("fixture", "/missing", "http://localhost/mcp", "http://localhost", "org", "nico")
            self.assertEqual("/original", os.environ["NICO_CONNECTIONS_FILE"])

    def test_nonfinite_json_is_rejected_in_requests_and_upstream_results(self):
        for value in ("NaN", "Infinity", "-Infinity", "1e999"):
            with self.subTest(value=value), self.assertRaises(ValueError):
                adapter.strict_json('{"value":' + value + '}')
        result = {"content": [{"type": "text", "text": '{"value":1e999}'}]}
        with self.assertRaisesRegex(adapter.read.ReadError, "invalid JSON"):
            adapter.visible_result("nico_get_metadata", {}, result)


if __name__ == "__main__":
    unittest.main()
