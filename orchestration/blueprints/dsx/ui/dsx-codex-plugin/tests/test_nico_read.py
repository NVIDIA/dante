# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Exercise the observational boundary and credential hygiene with local fixtures."""

import base64
import importlib.util
import io
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import threading
import unittest
from contextlib import redirect_stderr, redirect_stdout
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from unittest import mock
from urllib.parse import parse_qs, urlsplit

sys.path.insert(0, str(Path(__file__).parents[1] / "scripts"))
SPEC = importlib.util.spec_from_file_location("nico_read", Path(__file__).parents[1] / "scripts/nico_read.py")
read = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(read)
RESOURCE_ID = "3535814d-8705-4b7e-babf-3358a13fcbb0"
BEARER = "fixture-private-bearer"
SECRET = "fixture-client-secret"


class FixtureHandler(BaseHTTPRequestHandler):
    requests = []
    oauth_requests = 0

    def log_message(self, *args):
        pass

    def respond(self, payload, status=200, headers=None):
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        for key, value in (headers or {}).items():
            self.send_header(key, value)
        self.end_headers()
        self.wfile.write(json.dumps(payload).encode())

    def do_GET(self):
        self.requests.append(("GET", self.path, self.headers.get("Authorization")))
        path = urlsplit(self.path)
        if path.path.endswith("/redirect"):
            self.respond({}, 302, {"Location": "https://elsewhere.invalid/stolen"})
        elif path.path.endswith("/instance"):
            self.respond({"message": read.SAFE_REASONS[0], "token": BEARER, "detail": SECRET}, 403)
        elif path.path.endswith("/machine"):
            page = int(parse_qs(path.query).get("pageNumber", [1])[0])
            values = [{"id": "machine-1", "registrationToken": "hidden"}, {"id": "machine-2"}]
            self.respond(values[page - 1:page], headers={"X-Pagination": json.dumps({"pageNumber": page, "pageSize": 1, "total": 2})})
        elif path.path.endswith("/metadata"):
            self.respond({"version": "fixture", "nested": {"password": SECRET}, "echo": BEARER})
        else:
            self.respond([], headers={"X-Pagination": json.dumps({"pageNumber": 1, "pageSize": 100, "total": 0})})

    def do_POST(self):
        raw = self.rfile.read(int(self.headers["Content-Length"]))
        if self.path == "/token":
            type(self).oauth_requests += 1
            form = parse_qs(raw.decode())
            if form.get("client_secret") != [SECRET]:
                self.respond({"error_description": SECRET}, 401)
            else:
                self.respond({"access_token": BEARER})
            return
        self.respond({"error": "Unexpected POST"}, 405)


class ReadTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.server = ThreadingHTTPServer(("127.0.0.1", 0), FixtureHandler)
        cls.thread = threading.Thread(target=cls.server.serve_forever, daemon=True)
        cls.thread.start()
        cls.base = "http://127.0.0.1:" + str(cls.server.server_port)

    @classmethod
    def tearDownClass(cls):
        cls.server.shutdown()
        cls.server.server_close()
        cls.thread.join()

    def setUp(self):
        FixtureHandler.requests = []
        FixtureHandler.oauth_requests = 0
        self.profile = {"rest": {"base_url": self.base, "org": "test-org", "api_name": "nico"},
                        "auth": {"type": "token_command", "command": ["/trusted/token-helper"]}}
        self.reader = read.Reader(self.profile)
        self.reader.token = BEARER

    def test_read_boundary_denies_identity_initialization_and_traversal(self):
        for path in ("tenant", "tenant/current", "service-account/current", "infrastructure-provider", "machine/anything/reboot", "site/../tenant", "site%2F..%2Ftenant", "https://foreign.invalid/site", "site?org=other", "site/" + RESOURCE_ID + "/tenant-identity/token-delegation", "machine/gpu/stats"):
            with self.subTest(path=path), self.assertRaises(read.ReadError):
                self.reader.rest(path)
        self.assertEqual([], FixtureHandler.requests)

    def test_details_only_accept_real_uuid_shape(self):
        self.assertEqual(read.route_for("machine/" + RESOURCE_ID + "/health-report")[1], "machine/{machineId}/health-report")
        core_id = "fm100ht43juul4s1mlscuamp6vf0o0bas18lame70mnrl6b8adsu5uj9j50"
        self.assertEqual(read.route_for("machine/" + core_id + "/health-report")[1], "machine/{machineId}/health-report")
        with self.assertRaises(read.ReadError):
            read.route_for("machine/current")

    def test_pagination_reads_every_page_and_redacts(self):
        self.reader.profile["presentation"] = {"mode": "booth", "ui_base_url": "https://ui.example/nico-ui/",
                                                "site_hardware": {RESOURCE_ID: "simulated"}}
        result = self.reader.rest("machine", all_pages=True)
        self.assertEqual(["machine-1", "machine-2"], [x["id"] for x in result["data"]])
        self.assertEqual(2, result["pages"])
        self.assertTrue(result["complete"])
        observed = result["observation"]
        self.assertEqual("test-org", observed["target"]["organization"])
        self.assertIn("credential-visible", observed["visibility"])
        self.assertEqual("simulated", observed["presentation"]["site_hardware"][RESOURCE_ID])
        self.assertNotIn("ui_base_url", observed["presentation"])
        self.assertTrue(observed["observedAt"].endswith("+00:00"))
        self.assertNotIn("auth", observed)
        self.assertEqual("[REDACTED]", result["data"][0]["registrationToken"])
        self.assertTrue(all(request[2] == "Bearer " + BEARER for request in FixtureHandler.requests))

    def test_command_reads_saved_rest_target_with_pagination(self):
        output = io.StringIO()
        with mock.patch.object(read, "load_connection", return_value=("lab", self.profile)), \
                mock.patch.object(read, "acquire_token", return_value=BEARER), redirect_stdout(output):
            status = read.main(["--connection", "lab", "rest", "machine", "--all"])
        self.assertEqual(0, status)
        result = json.loads(output.getvalue())
        self.assertTrue(result["complete"])
        self.assertEqual(2, result["pages"])
        self.assertTrue(all(method == "GET" and path.startswith("/v2/org/test-org/nico/machine?")
                            for method, path, _ in FixtureHandler.requests))
        self.assertNotIn(BEARER, output.getvalue())

    def test_unsupported_interface_fails_before_credentials_or_network(self):
        with mock.patch.object(read, "load_connection") as load, \
                mock.patch.object(read, "http_json") as send, redirect_stderr(io.StringIO()):
            with self.assertRaises(SystemExit) as raised:
                read.main(["tools"])
        self.assertEqual(2, raised.exception.code)
        load.assert_not_called()
        send.assert_not_called()

    def test_batch_reuses_authentication_paginates_and_deduplicates(self):
        output = io.StringIO()
        with mock.patch.object(read, "load_connection", return_value=("lab", self.profile)), \
                mock.patch.object(read, "acquire_token", return_value=BEARER) as token, redirect_stdout(output):
            status = read.main(["--connection", "lab", "batch", "machines", "sites", "machines"])
        token.assert_called_once()
        self.assertEqual(0, status)
        result = json.loads(output.getvalue())
        self.assertTrue(result["complete"])
        self.assertEqual(["machine-1", "machine-2"], [row["id"] for row in result["data"]["machines"]["data"]])
        self.assertEqual(2, result["data"]["machines"]["pages"])
        self.assertEqual(3, len(FixtureHandler.requests))
        self.assertNotIn(BEARER, output.getvalue())
        self.assertNotIn("hidden", output.getvalue())

    def test_batch_preserves_failed_collection_and_continues_independent_reads(self):
        output = io.StringIO()
        with mock.patch.object(read, "load_connection", return_value=("lab", self.profile)), \
                mock.patch.object(read, "acquire_token", return_value=BEARER), redirect_stdout(output):
            status = read.main(["--connection", "lab", "batch", "instances", "machines"])
        result = json.loads(output.getvalue())
        self.assertEqual(1, status)
        self.assertFalse(result["complete"])
        self.assertFalse(result["data"]["instances"]["complete"])
        self.assertIn("HTTP 403", result["data"]["instances"]["error"])
        self.assertTrue(result["data"]["machines"]["complete"])
        self.assertEqual(2, len(result["data"]["machines"]["data"]))
        self.assertNotIn(BEARER, output.getvalue())
        self.assertNotIn(SECRET, output.getvalue())

    def test_batch_retains_join_keys_and_filters_only_supported_collections(self):
        rows = {
            "tenant/account": [{"id": "account-1", "tenantId": "tenant-1", "tenantOrg": "org-1", "status": "Ready"}],
            "allocation": [{"id": "allocation-1", "tenantId": "tenant-1", "siteId": RESOURCE_ID}],
            "site": [{"id": RESOURCE_ID, "name": "lab"}],
        }
        def collect(path, query, all_pages):
            self.assertTrue(all_pages)
            self.assertEqual({"siteId": RESOURCE_ID} if path == "allocation" else {}, query)
            return {"data": rows[path], "complete": True}
        with mock.patch.object(self.reader, "rest", side_effect=collect):
            result = read.batch_read(self.reader, ["tenants", "allocations", "sites"], site=RESOURCE_ID)
        self.assertTrue(result["complete"])
        for name, path in (("tenants", "tenant/account"), ("allocations", "allocation"), ("sites", "site")):
            self.assertEqual(rows[path], result["data"][name]["data"])

    def test_batch_invalid_scope_fails_before_network(self):
        with self.assertRaisesRegex(read.ReadError, "verified UUID"):
            read.batch_read(self.reader, ["machines"], site="lab")
        self.assertEqual([], FixtureHandler.requests)

    def test_batch_projection_and_full_mode_preserve_coverage(self):
        rows = [{"id": str(i), "nested": {"value": i}} for i in range(25)]
        with mock.patch.object(self.reader, "rest", return_value={"data": rows, "complete": False, "error": "partial"}):
            compact = read.batch_read(self.reader, ["machines"])
            full = read.batch_read(self.reader, ["machines"], compact=False)
        self.assertFalse(compact["complete"])
        self.assertFalse(full["complete"])
        self.assertEqual(5, compact["data"]["machines"]["projection"]["omitted_rows"])
        self.assertEqual(["nested"], compact["data"]["machines"]["projection"]["omitted_fields_in_displayed_rows"])
        self.assertEqual(rows, full["data"]["machines"]["data"])

    def test_failed_rest_read_stops_without_an_alternate_service_request(self):
        with self.assertRaisesRegex(read.ReadError, "HTTP 403"):
            self.reader.rest("instance")
        self.assertEqual([("GET", "/v2/org/test-org/nico/instance", "Bearer " + BEARER)],
                         FixtureHandler.requests)

    def test_missing_and_repeated_pagination_never_claim_complete(self):
        with mock.patch.object(read, "http_json", return_value=([{"id": 1}], {})), self.assertRaisesRegex(read.ReadError, "pagination"):
            self.reader.rest("site", all_pages=True)
        with mock.patch.object(read, "http_json", side_effect=[([{"id": 1}], {"X-Pagination": json.dumps({"pageNumber": n, "pageSize": 1, "total": 3})}) for n in (1, 2)]):
            result = self.reader.rest("site", all_pages=True)
            self.assertFalse(result["complete"])
            self.assertEqual([{"id": 1}], result["data"])
            self.assertIn("repeated", result["error"])

    def test_overlapping_or_drifting_pages_preserve_partial_evidence(self):
        def page(items, number, total=4, size=2):
            return items, {"X-Pagination": json.dumps({"pageNumber": number, "pageSize": size, "total": total})}
        cases = (
            (page([{"id": "B", "status": "Ready"}, {"id": "C"}], 2), "overlap", ["A", "B", "C"]),
            (page([{"id": "C"}], 2, total=3), "changed", ["A", "B", "C"]),
            (page([{"id": "C"}, {"id": "D"}], 2, total=5), "changed", ["A", "B", "C", "D"]),
            (page([{"id": "C"}], 2, size=1), "changed", ["A", "B", "C"]),
            (page([{"id": "C"}], 2), "length", ["A", "B", "C"]),
        )
        for second, reason, ids in cases:
            with self.subTest(reason=reason, second=second):
                first = page([{"id": "A"}, {"id": "B", "status": "Pending"}], 1)
                with mock.patch.object(read, "http_json", side_effect=[first, second]):
                    result = self.reader.rest("site", all_pages=True)
                self.assertFalse(result["complete"])
                self.assertIn(reason, result["error"])
                self.assertEqual(ids, [item["id"] for item in result["data"]])

    def test_duplicates_within_one_page_and_excess_rows_never_claim_complete(self):
        for all_pages in (False, True):
            for body in ([{"id": "A"}, {"id": "A"}], [{"id": "A"}, {"id": "B"}, {"id": "C"}]):
                with self.subTest(all_pages=all_pages, body=body):
                    header = {"X-Pagination": json.dumps({"pageNumber": 1, "pageSize": 2, "total": 2})}
                    with mock.patch.object(read, "http_json", return_value=(body, header)):
                        result = self.reader.rest("site", all_pages=all_pages)
                    self.assertFalse(result["complete"])

    def test_workload_routes_are_observational_paginated_and_ids_are_checked(self):
        resources = {
            "expected-machine": "expectedMachineId", "vpc": "vpcId", "vpc-prefix": "vpcPrefixId",
            "subnet": "subnetId", "operating-system": "operatingSystemId",
            "infiniband-partition": "infiniBandPartitionId", "nvlink-logical-partition": "nvLinkLogicalPartitionId",
        }
        for resource, parameter in resources.items():
            with self.subTest(resource=resource):
                result = self.reader.rest(resource, all_pages=True)
                self.assertTrue(result["complete"])
                self.assertEqual("GET", FixtureHandler.requests[-1][0])
                self.assertIn("pageNumber=1", FixtureHandler.requests[-1][1])
                self.assertEqual(resource + "/{" + parameter + "}", read.route_for(resource + "/" + RESOURCE_ID)[1])
                for suffix in ("current", "validate", "../tenant", RESOURCE_ID + "/reboot"):
                    with self.assertRaises(read.ReadError):
                        self.reader.rest(resource + "/" + suffix)


    def test_safe_request_errors_preserve_status_without_raw_messages(self):
        for code, category in ((401, "authentication"), (403, "authorization"),
                               (404, "not found"), (429, "rate limited"), (503, "service failure")):
            with self.subTest(code=code):
                error = read.safe_failure("REST request failed", f"API error {code}: private-error-canary")
                self.assertIn(f"HTTP {code}: {category}", str(error))
                self.assertNotIn("private-error-canary", str(error))
        self.assertEqual("REST request failed; response details withheld",
                         str(read.safe_failure("REST request failed", "unstructured private-error-canary")))

    def test_transport_errors_have_safe_distinct_categories(self):
        for error, expected in ((TimeoutError("private"), "timed out"),
                                (ConnectionRefusedError("private"), "refused"),
                                (read.socket.gaierror("private"), "resolved"),
                                (read.ssl.SSLError("private"), "TLS"),
                                (ValueError("private"), "JSON")):
            safe = str(read.transport_failure(read.urllib.error.URLError(error)))
            self.assertIn(expected, safe)
            self.assertNotIn("private", safe)

    def test_malformed_pagination_fails_cleanly_in_both_read_modes(self):
        valid = {"pageNumber": 1, "pageSize": 100, "total": 1}
        malformed = [[], 1, False, "invalid", {}]
        for field, values in (("total", ("1", False, -1)),
                              ("pageSize", ("100", True, 0)),
                              ("pageNumber", ("1", True, 0))):
            malformed.extend(valid | {field: value} for value in values)
        for all_pages in (False, True):
            for pagination in malformed:
                with self.subTest(all_pages=all_pages, pagination=pagination):
                    with mock.patch.object(read, "http_json", return_value=([{"id": 1}], {"X-Pagination": json.dumps(pagination)})):
                        with self.assertRaisesRegex(read.ReadError, "pagination"):
                            self.reader.rest("site", all_pages=all_pages)

    def test_single_page_coverage_uses_validated_pagination(self):
        cases = ((None, False),
                 ({"pageNumber": 1, "pageSize": 1, "total": 1}, True),
                 ({"pageNumber": 1, "pageSize": 1, "total": 2}, False),
                 ({"pageNumber": 2, "pageSize": 1, "total": 1}, False))
        for pagination, complete in cases:
            with self.subTest(pagination=pagination):
                headers = {"X-Pagination": json.dumps(pagination)} if pagination is not None else {}
                with mock.patch.object(read, "http_json", return_value=([{"id": 1}], headers)):
                    result = self.reader.rest("site")
                self.assertEqual(complete, result["complete"])
                self.assertEqual([{"id": 1}], result["data"])

    def test_health_reports_are_complete_without_pagination_or_extra_requests(self):
        path = "machine/" + RESOURCE_ID + "/health-report"
        for all_pages in (False, True):
            for reports in ([], [{"source": "agent", "success": True}, {"source": "hardware", "success": True}]):
                with self.subTest(all_pages=all_pages, reports=reports):
                    with mock.patch.object(read, "http_json", return_value=(reports, {})) as request:
                        result = self.reader.rest(path, all_pages=all_pages)
                    self.assertTrue(result["complete"])
                    self.assertEqual(reports, result["data"])
                    self.assertEqual(1, result["pages"])
                    request.assert_called_once()
                    self.assertNotIn("?", request.call_args.args[0])
        with self.assertRaisesRegex(read.ReadError, "does not support pagination"):
            self.reader.rest(path, query={"pageNumber": 1})
        with mock.patch.object(read, "http_json", return_value=({"unexpected": "shape"}, {})):
            with self.assertRaisesRegex(read.ReadError, "Expected an array"):
                self.reader.rest(path, all_pages=True)

    def test_page_failure_preserves_already_collected_evidence(self):
        first = ([{"id": 1, "token": BEARER}], {"X-Pagination": json.dumps({"pageNumber": 1, "pageSize": 1, "total": 3})})
        with mock.patch.object(read, "http_json", side_effect=[first, read.ReadError("HTTP 503; response details withheld")]):
            result = self.reader.rest("site", all_pages=True)
        self.assertFalse(result["complete"])
        self.assertEqual(1, result["pages"])
        self.assertEqual(1, result["data"][0]["id"])
        self.assertNotIn(BEARER, json.dumps(result))
        self.assertIn("503", result["error"])
        self.assertIn("credential-visible", result["observation"]["visibility"])

    def test_rest_diagnostic_preserves_safe_reason_but_not_secrets(self):
        with self.assertRaises(read.ReadError) as result:
            self.reader.rest("instance")
        message = str(result.exception)
        self.assertIn("HTTP 403", message)
        self.assertIn(read.SAFE_REASONS[0], message)
        self.assertNotIn(SECRET, message)
        self.assertNotIn(BEARER, message)

    def test_nested_secrets_and_bearer_echo_redacted(self):
        result = self.reader.rest("metadata")
        self.assertNotIn(SECRET, json.dumps(result))
        self.assertNotIn(BEARER, json.dumps(result))
        self.assertEqual("fixture", result["data"]["version"])

    def test_os_image_url_credentials_are_redacted_through_rest(self):
        image_url = ("https://fixture-user:fixture-password@images.example/os.img?version=2"
                     "&X-Amz-Credential=fixture-credential&X-Amz-Signature=fixture-signature"
                     "&X-Amz-Security-Token=fixture-session")
        payload = {"id": RESOURCE_ID, "imageUrl": image_url, "imageAuthToken": "fixture-image-token"}
        with mock.patch.object(read, "http_json", return_value=(payload, {})):
            result = self.reader.rest("operating-system/" + RESOURCE_ID)["data"]
        self.assertIn("images.example/os.img?version=2", result["imageUrl"])
        for secret in ("fixture-user", "fixture-password", "fixture-credential", "fixture-signature", "fixture-session", "fixture-image-token"):
            self.assertNotIn(secret, json.dumps(result))

    def test_embedded_signed_urls_are_redacted_without_changing_ordinary_urls(self):
        ordinary = "https://images.example/os.img?version=2&arch=arm64#download"
        self.assertEqual(ordinary, read.redact(ordinary))
        for query in ("sig", "Signature", "X-Goog-Signature", "AWSAccessKeyId", "GoogleAccessId", "Key-Pair-Id", "Policy", "%74oken"):
            value = f"Fetch https://images.example/os.img?version=2&{query}=fixture-url-canary then continue."
            result = read.redact(value)
            self.assertNotIn("fixture-url-canary", result)
            self.assertIn("version=2", result)
            self.assertTrue(result.endswith(" then continue."))
        result = read.redact("https://images.example/os.img#access_token=fixture-fragment-canary")
        self.assertNotIn("fixture-fragment-canary", result)

    def test_redirects_are_not_followed(self):
        with self.assertRaisesRegex(read.ReadError, "redirect refused"):
            read.http_json(self.base + "/redirect", headers=self.reader.headers())

    def test_transport_rejects_untrusted_plaintext_and_credentials(self):
        for url in ("http://10.1.2.3:8080", "https://token@example.com", "https://@example.com", "http://127.0.0.1:0", "https://example.com\n/path", "file:///etc/passwd", "https://example.com/../api", "https://example.com?token=bad"):
            with self.subTest(url=url), self.assertRaises(read.ReadError):
                read.valid_url(url)
        self.assertEqual("http://[::1]:8080", read.valid_url("http://[::1]:8080"))


    def test_kubernetes_auth_reacquires_each_reader_and_reads_exact_secret(self):
        auth = {"type": "kubernetes_client_credentials", "kubectl": "/snap/bin/kubectl", "context": "microk8s", "namespace": "nico", "secret_name": "oidc-client", "secret_key": "client-secret", "token_url": self.base + "/token", "client_id": "fixture-api"}
        secret_json = json.dumps({"data": {"client-secret": base64.b64encode(SECRET.encode()).decode()}}).encode()
        self.profile["auth"] = auth
        with mock.patch.object(read.subprocess, "run", return_value=subprocess.CompletedProcess([], 0, secret_json, b"")) as run:
            for _ in range(2):
                reader = read.Reader(self.profile)
                reader.rest("metadata")
                reader.rest("metadata")
            self.assertEqual(2, run.call_count)
            self.assertEqual(["/snap/bin/kubectl", "--context", "microk8s", "--namespace", "nico", "get", "secret", "oidc-client", "-o", "json", "--request-timeout=15s"], run.call_args.args[0])
        self.assertEqual(2, FixtureHandler.oauth_requests)

    def test_token_command_has_no_shell_and_errors_hide_secret_output(self):
        with mock.patch.object(read.subprocess, "run", return_value=subprocess.CompletedProcess([], 1, SECRET.encode(), BEARER.encode())) as run:
            with self.assertRaises(read.ReadError) as error:
                read.acquire_token(self.profile["auth"])
            self.assertNotIn(SECRET, str(error.exception))
            self.assertNotIn(BEARER, str(error.exception))
            self.assertNotIn("shell", run.call_args.kwargs)
        with mock.patch.object(read.subprocess, "run", side_effect=subprocess.TimeoutExpired("private", 20, output=SECRET)):
            with self.assertRaisesRegex(read.ReadError, "timed out"):
                read.acquire_token(self.profile["auth"])

    def test_registry_selection_default_explicit_and_ambiguity(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "connections.json"
            registry = {"version": 1, "connections": {"local": self.profile}}
            path.write_text(json.dumps(registry))
            with mock.patch.dict(read.os.environ, {"NICO_CONNECTIONS_FILE": str(path)}):
                self.assertEqual("local", read.load_connection()[0])
                del registry["connections"]["local"]["rest"]["api_name"]
                path.write_text(json.dumps(registry))
                self.assertEqual("nico", read.load_connection()[1]["rest"]["api_name"])
                registry["connections"]["another"] = self.profile
                path.write_text(json.dumps(registry))
                with self.assertRaisesRegex(read.ReadError, "Select"):
                    read.load_connection()
                self.assertEqual("another", read.load_connection("another")[0])
                registry["default"] = "local"
                path.write_text(json.dumps(registry))
                self.assertEqual("local", read.load_connection()[0])
                with self.assertRaisesRegex(read.ReadError, "does not exist"):
                    read.load_connection("missing")


if __name__ == "__main__":
    unittest.main()
