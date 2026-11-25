# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

import concurrent.futures
import http.client
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import importlib.util
import json
import os
from pathlib import Path
import re
import socket
import subprocess
import tempfile
import threading
import unittest
from urllib.parse import parse_qs
import zipfile


ROOT = Path(__file__).resolve().parent.parent
spec = importlib.util.spec_from_file_location("portable_server", ROOT / "portable/server.py")
portable = importlib.util.module_from_spec(spec)
spec.loader.exec_module(portable)


class Backend(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def respond(self, status, body, headers=None):
        encoded = json.dumps(body).encode()
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(encoded)))
        for key, value in (headers or {}).items():
            self.send_header(key, value)
        self.end_headers()
        self.wfile.write(encoded)

    def handle_request(self):
        body = self.rfile.read(int(self.headers.get("Content-Length", 0)))
        if self.path == "/token":
            self.server.token_requests.append(parse_qs(body.decode()))
            self.respond(self.server.token_status, {"access_token": f"private-token-{len(self.server.token_requests)}",
                                                    "expires_in": 300, "private": "do-not-expose"})
            return
        self.server.requests.append({"method": self.command, "path": self.path, "body": body,
                                     "authorization": self.headers.get("Authorization"),
                                     "cookie": self.headers.get("Cookie")})
        status = self.server.statuses.pop(0) if self.server.statuses else 200
        if status == 302:
            self.respond(status, {}, {"Location": "http://untrusted.invalid/steal"})
        elif status == 200 and self.path == "/gateway/v2/org/demo-org/nico/site?pageNumber=1&pageSize=1":
            self.respond(200, [])
        else:
            self.respond(status, {"message": "Expected API result"}, {"X-Pagination": '{"total":2}', "Set-Cookie": "upstream-secret=value"})

    do_GET = handle_request
    do_POST = handle_request
    do_PATCH = handle_request
    do_DELETE = handle_request


class PortableServerTests(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory(prefix="nico portable test ")
        self.bundle = Path(self.tmp.name)
        (self.bundle / "web").mkdir()
        (self.bundle / "web/index.html").write_text("<!doctype html><title>Test NICo</title>")
        (self.bundle / "web/app.js").write_text("// app")
        (self.bundle / "web/config.js").write_text("mock config must be overridden")
        (self.bundle / "secret.env").write_text("outside-web-secret")
        self.backend = ThreadingHTTPServer(("127.0.0.1", 0), Backend)
        self.backend.token_requests = []
        self.backend.requests = []
        self.backend.token_status = 200
        self.backend.statuses = []
        self.backend_thread = threading.Thread(target=self.backend.serve_forever, daemon=True)
        self.backend_thread.start()
        base = f"http://127.0.0.1:{self.backend.server_port}"
        self.env = {"NICO_REST_URL": base + "/gateway/", "NICO_TOKEN_URL": base + "/token",
                    "NICO_ORGANIZATION": "demo-org", "NICO_CLIENT_ID": "demo-client",
                    "NICO_CLIENT_SECRET": "secret & = ' ü", "NICO_UI_PORT": "8080"}
        self.server = portable.DemoServer(portable.Settings(self.env, self.bundle), ("127.0.0.1", 0))
        self.thread = threading.Thread(target=self.server.serve_forever, daemon=True)
        self.thread.start()
        self.origin = f"http://127.0.0.1:{self.server.server_port}"
        self.api = "/proxy/nico-rest/v2/org/demo-org/nico/instance"

    def tearDown(self):
        for server, thread in ((self.server, self.thread), (self.backend, self.backend_thread)):
            server.shutdown()
            server.server_close()
            thread.join()
        self.tmp.cleanup()

    def request(self, path, method="GET", body=None, headers=None):
        connection = http.client.HTTPConnection("127.0.0.1", self.server.server_port, timeout=3)
        connection.request(method, path, body=body, headers=headers or {})
        response = connection.getresponse()
        result = response.status, dict(response.headers), response.read()
        connection.close()
        return result

    def test_serves_both_paths_and_never_exposes_private_files_or_tokens(self):
        for path in ("/", "/nico-ui/", "/nico-ui/app.js"):
            self.assertEqual(self.request(path)[0], 200)
        for path in ("/config.js", "/nico-ui/config.js"):
            status, _, content = self.request(path)
            self.assertEqual(status, 200)
            self.assertIn(b'"serverAuthEnabled": true', content)
            for forbidden in (b"secret", b"private-token", b"client_id", b"mock"):
                self.assertNotIn(forbidden, content)
        for path in ("/secret.env", "/server.py", "/run.sh", "/web", "/.env", "/nico-ui/../secret.env",
                     "/install-codex-plugin.py", "/codex-marketplace/.agents/plugins/marketplace.json",
                     "/%2e%2e/secret.env", "/%252e%252e/secret.env"):
            self.assertIn(self.request(path)[0], (400, 404))
        (self.bundle / "web/escape.js").symlink_to(self.bundle / "secret.env")
        self.assertEqual(self.request("/escape.js")[0], 404)

    def test_serves_kubernetes_svg_without_allowing_files_outside_web(self):
        icon = (ROOT / "vendor/kubernetes-logo.svg").read_bytes()
        (self.bundle / "web/vendor").mkdir()
        (self.bundle / "web/vendor/kubernetes-logo.svg").write_bytes(icon)
        for path in ("/vendor/kubernetes-logo.svg", "/nico-ui/vendor/kubernetes-logo.svg"):
            status, headers, content = self.request(path)
            self.assertEqual(status, 200)
            self.assertEqual(headers["Content-Type"], "image/svg+xml")
            self.assertEqual(content, icon)
        (self.bundle / "web/escape.svg").symlink_to(self.bundle / "secret.env")
        self.assertEqual(self.request("/nico-ui/escape.svg")[0], 404)

    def test_serves_deployment_reference_png_without_allowing_files_outside_web(self):
        diagram = (ROOT / "assets/launchlayer-vmaas-deployment.png").read_bytes()
        (self.bundle / "web/assets").mkdir()
        (self.bundle / "web/assets/launchlayer-vmaas-deployment.png").write_bytes(diagram)
        for path in ("/assets/launchlayer-vmaas-deployment.png", "/nico-ui/assets/launchlayer-vmaas-deployment.png"):
            status, headers, content = self.request(path)
            self.assertEqual(status, 200)
            self.assertEqual(headers["Content-Type"], "image/png")
            self.assertEqual(content, diagram)
        (self.bundle / "web/escape.png").symlink_to(self.bundle / "secret.env")
        self.assertEqual(self.request("/nico-ui/escape.png")[0], 404)

    def test_proxy_preserves_path_query_body_status_and_pagination(self):
        body = b'{"name":"demo instance"}'
        self.backend.statuses = [409]
        status, headers, content = self.request(self.api + "?siteId=site%2Fa&pageNumber=2", "POST", body,
                                               {"Origin": self.origin, "Content-Type": "application/json",
                                                "Authorization": "Bearer browser-wrong", "Cookie": "private-cookie"})
        self.assertEqual(status, 409)
        self.assertEqual(json.loads(content)["message"], "Expected API result")
        self.assertEqual(headers["X-Pagination"], '{"total":2}')
        self.assertNotIn("Set-Cookie", headers)
        self.assertEqual(self.backend.requests[0], {"method": "POST", "path": "/gateway/v2/org/demo-org/nico/instance?siteId=site%2Fa&pageNumber=2",
                                                   "body": body, "authorization": "Bearer private-token-1", "cookie": None})
        self.assertEqual(self.backend.token_requests[0]["client_secret"], [self.env["NICO_CLIENT_SECRET"]])

    def test_delete_without_body_matches_browser_client(self):
        self.assertEqual(self.request(self.api + "/instance-id", "DELETE", headers={"Origin": self.origin})[0], 200)
        self.assertEqual(self.backend.requests[0]["method"], "DELETE")

    def test_rejects_cross_origin_rebinding_other_org_and_traversal(self):
        for headers in ({"Origin": "https://untrusted.example"}, {"Host": "untrusted.example"},
                        {"Sec-Fetch-Site": "cross-site"}):
            self.assertEqual(self.request(self.api, headers=headers)[0], 403)
        self.assertEqual(self.request(self.api.replace("demo-org", "other-org"))[0], 403)
        self.assertEqual(self.request(self.api + "/%252e%252e/%252e%252e")[0], 400)
        self.assertEqual(self.request(self.api, "POST", b"bad", {"Content-Type": "application/json"})[0], 403)
        self.assertEqual(self.request(self.api, "POST", b"bad", {"Origin": self.origin, "Content-Type": "text/plain"})[0], 415)
        self.assertEqual(self.backend.requests, [])
        self.assertEqual(self.backend.token_requests, [])

    def test_token_is_cached_and_refreshed_once_for_concurrent_requests(self):
        provider = self.server.tokens
        self.assertEqual(provider.get(), "private-token-1")
        provider.expires_at = 0
        with concurrent.futures.ThreadPoolExecutor(max_workers=8) as pool:
            tokens = list(pool.map(lambda _: provider.get(), range(20)))
        self.assertEqual(set(tokens), {"private-token-2"})
        self.assertEqual(len(self.backend.token_requests), 2)

    def test_rejected_get_refreshes_once_but_mutations_are_not_replayed(self):
        self.backend.statuses = [401, 200]
        self.assertEqual(self.request(self.api)[0], 200)
        self.assertEqual(len(self.backend.requests), 2)
        self.assertEqual(len(self.backend.token_requests), 2)
        self.backend.statuses = [401]
        self.assertEqual(self.request(self.api, "POST", b"{}", {"Origin": self.origin, "Content-Type": "application/json"})[0], 401)
        self.assertEqual(len(self.backend.requests), 3)
        self.assertEqual(len(self.backend.token_requests), 2)
        self.assertEqual(self.request(self.api)[0], 200)
        self.assertEqual(len(self.backend.token_requests), 3)

    def test_upstream_redirect_and_authentication_error_do_not_leak_credentials(self):
        self.backend.token_status = 401
        status, _, content = self.request(self.api)
        self.assertEqual(status, 502)
        self.assertIn(b"Token endpoint returned HTTP 401", content)
        self.assertNotIn(b"do-not-expose", content)
        self.backend.token_status = 200
        self.backend.statuses = [302]
        status, _, content = self.request(self.api)
        self.assertEqual(status, 502)
        self.assertIn(b"redirected", content)
        self.assertEqual(len(self.backend.requests), 1)

    def test_configuration_fails_closed_and_secret_file_is_supported(self):
        for changes in ({"NICO_CLIENT_SECRET": ""}, {"NICO_TOKEN_URL": "http://user:secret@localhost/token"},
                        {"NICO_REST_URL": "file:///etc/passwd"}, {"NICO_UI_PORT": "0"},
                        {"NICO_REQUEST_TIMEOUT": "nan"}, {"NICO_SSH_ACCESS_JSON": '{"site":{"host":"-invalid"}}'}):
            with self.assertRaises(portable.ConfigurationError):
                portable.Settings({**self.env, **changes}, self.bundle)
        path = self.bundle / "client-secret"
        path.write_text("file-secret\n")
        settings = portable.Settings({**self.env, "NICO_CLIENT_SECRET": "", "NICO_CLIENT_SECRET_FILE": str(path)}, self.bundle)
        self.assertEqual(settings.secret, "file-secret")

    def test_network_access_requires_configured_public_origin_and_keeps_origin_checks(self):
        for change in ({"NICO_UI_BIND_ADDRESS": "0.0.0.0"},
                       {"NICO_UI_PUBLIC_ORIGIN": "https://demo:8080"},
                       {"NICO_UI_PUBLIC_ORIGIN": "http://demo:9999"},
                       {"NICO_UI_PUBLIC_ORIGIN": "http://demo:8080/path"},
                       {"NICO_UI_BIND_ADDRESS": "invalid"}):
            with self.subTest(change=change), self.assertRaises(portable.ConfigurationError):
                portable.Settings({**self.env, **change}, self.bundle)
        settings = portable.Settings({**self.env, "NICO_UI_BIND_ADDRESS": "0.0.0.0",
                                      "NICO_UI_PUBLIC_ORIGIN": "http://demo.example:8080"}, self.bundle)
        self.assertEqual(settings.bind_address, "0.0.0.0")
        self.server.settings.public_origin = settings.public_origin
        headers = {"Host": "demo.example:8080", "Origin": "http://demo.example:8080"}
        self.assertEqual(self.request("/config.js", headers=headers)[0], 200)
        self.assertEqual(self.request(self.api, "POST", b'{}', {**headers, "Content-Type": "application/json"})[0], 200)
        self.assertEqual(self.request(self.api, headers={**headers, "Origin": "http://other.example:8080"})[0], 403)
        self.assertEqual(self.request("/config.js", headers={"Host": "other.example:8080"})[0], 403)

    def test_simple_vm_settings_and_multisite_override(self):
        settings = {**self.env, "NICO_SITE_ID": "site-a", "NICO_VM_COMMAND": "/opt/demo/vm",
                    "NICO_VM_MODE": "ssh", "NICO_VM_HOST": "operator@vm-host", "NICO_VM_PROXY_JUMP": "hop1,hop2"}
        remote = portable.Settings(settings, self.bundle)
        self.assertEqual(remote.ssh_access, {"site-a": {"mode": "ssh", "host": "operator@vm-host", "vmCommand": "/opt/demo/vm", "proxyJump": "hop1,hop2"}})
        local = portable.Settings({**settings, "NICO_VM_MODE": "local"}, self.bundle)
        self.assertEqual(local.ssh_access, {"site-a": {"mode": "local", "vmCommand": "/opt/demo/vm"}})
        self.assertTrue(local.terminal_enabled)
        disabled = portable.Settings({**settings, "NICO_VM_MODE": "off"}, self.bundle)
        self.assertFalse(disabled.ssh_access)
        self.assertFalse(disabled.terminal_enabled)
        mapping = {"other-site": {"mode": "local", "vmCommand": "/other/vm"}}
        override = portable.Settings({**settings, "NICO_SSH_ACCESS_JSON": json.dumps(mapping)}, self.bundle)
        self.assertEqual(override.ssh_access, mapping)
        for change in ({"NICO_SITE_ID": ""}, {"NICO_VM_MODE": "auto"}, {"NICO_VM_HOST": ""}):
            with self.subTest(change=change), self.assertRaises(portable.ConfigurationError):
                portable.Settings({**settings, **change}, self.bundle)

    def test_example_lists_every_supported_environment_setting(self):
        source = "\n".join((ROOT / "portable" / name).read_text() for name in ("server.py", "kubernetes.py", "install-codex-plugin.py"))
        names = set(re.findall(r'(?:env.get|required)\("((?:NICO_|DSX_|CODEX_)[A-Z0-9_]+)"', source)) | {"NICO_PYTHON"}
        example = (ROOT / "portable/demo.env.example").read_text()
        assignments = set(re.findall(r"^([A-Z0-9_]+)=", example, re.MULTILINE))
        self.assertEqual(names - assignments, set(), "Add every new option to demo.env.example")
        subprocess.run(["bash", "-n", str(ROOT / "portable/demo.env.example")], check=True, capture_output=True)

    def test_packaged_zip_runs_outside_repository_and_rebuild_is_reproducible(self):
        # Freshly regenerate assets twice, with no npm packages or DANTE executable.
        output = self.bundle / "demo.zip"
        command = ["npm", "run", "package:portable", "--", "--output", str(output)]
        subprocess.run(command, cwd=ROOT, check=True, capture_output=True)
        first = output.read_bytes()
        subprocess.run(command, cwd=ROOT, check=True, capture_output=True)
        self.assertEqual(first, output.read_bytes())
        with zipfile.ZipFile(output) as archive:
            names = archive.namelist()
            self.assertIn("dsx-demo/web/onboarding-bulk.js", names)
            for name in ("kubernetes-logo.svg", "kubernetes-logo.svg.license", "kubernetes-logo-LICENSE", "kubernetes-LICENSE"):
                self.assertEqual(archive.read("dsx-demo/web/vendor/" + name), (ROOT / "vendor" / name).read_bytes())
            self.assertEqual(archive.read("dsx-demo/web/assets/launchlayer-vmaas-deployment.png"), (ROOT / "assets/launchlayer-vmaas-deployment.png").read_bytes())
            self.assertIn("dsx-demo/kubernetes.py", names)
            self.assertEqual(archive.read("dsx-demo/STATION.md"), (ROOT / "portable/STATION.md").read_bytes())
            self.assertEqual(archive.read("dsx-demo/demo.env"), (ROOT / "portable/demo.env.example").read_bytes())
            self.assertEqual(archive.getinfo("dsx-demo/demo.env").external_attr >> 16 & 0o777, 0o600)
            self.assertNotIn("dsx-demo/.env", names)
            self.assertNotIn("dsx-demo/dante", names)
            self.assertTrue(archive.getinfo("dsx-demo/run.sh").external_attr >> 16 & 0o111)
            self.assertTrue(archive.getinfo("dsx-demo/install-codex-plugin.sh").external_attr >> 16 & 0o111)
            self.assertEqual(archive.read("dsx-demo/web/app.js"), (ROOT / "app.js").read_bytes())
            plugin = "dsx-demo/codex-marketplace/plugins/dsx-codex-plugin/"
            self.assertEqual(archive.read(plugin + "scripts/nico_read.py"), (ROOT.parent / "dsx-codex-plugin/scripts/nico_read.py").read_bytes())
            self.assertEqual(len([name for name in names if name.startswith(plugin + "skills/") and name.endswith("/SKILL.md")]), 9)
            self.assertFalse(any("__pycache__" in name or name.endswith((".pyc", "/connections.json", "/.env")) for name in names))
            archive.extractall(self.bundle / "unpacked")
        extracted = self.bundle / "unpacked/dsx-demo"
        # The runtime's PATH cannot find Node, npm, DANTE, Docker, or repo helpers.
        tools = self.bundle / "tools"
        tools.mkdir()
        import shutil
        import sys
        for name, executable in (("python3", sys.executable), ("dirname", shutil.which("dirname"))):
            (tools / name).symlink_to(executable)
        env_file = self.bundle / "demo.env"
        import shlex
        # The developer may already be serving the demo on its default port.
        # Let the OS select a spare port for this independent packaged check.
        with socket.socket() as available:
            available.bind(('127.0.0.1', 0))
            self.env['NICO_UI_PORT'] = str(available.getsockname()[1])
        env_file.write_text("\n".join(f"{name}={shlex.quote(value)}" for name, value in self.env.items()) + "\n")
        result = subprocess.run([shutil.which("bash"), str(extracted / "run.sh"), str(env_file), "--check"],
                                cwd=self.bundle, env={"PATH": str(tools)}, capture_output=True, text=True, timeout=10)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("token acquisition OK", result.stdout)
        self.assertIn("NICo REST site-list access OK", result.stdout)
        self.assertNotIn(self.env["NICO_CLIENT_SECRET"], result.stdout + result.stderr)
        # A valid token alone must not hide a failed API or a port collision on
        # a station that already hosts DSX and model services.
        self.backend.statuses = [503]
        result = subprocess.run([shutil.which("bash"), str(extracted / "run.sh"), str(env_file), "--check"],
                                cwd=self.bundle, env={"PATH": str(tools)}, capture_output=True, text=True, timeout=10)
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("NICo inventory returned HTTP 503", result.stderr)
        self.assertNotIn("site-list access OK", result.stdout)
        wrong_api_env = {**self.env, "NICO_REST_URL": self.env["NICO_REST_URL"] + "wrong-root/"}
        env_file.write_text("\n".join(f"{name}={shlex.quote(value)}" for name, value in wrong_api_env.items()) + "\n")
        result = subprocess.run([shutil.which("bash"), str(extracted / "run.sh"), str(env_file), "--check"],
                                cwd=self.bundle, env={"PATH": str(tools)}, capture_output=True, text=True, timeout=10)
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("unexpected site list", result.stderr)
        busy_env = {**self.env, "NICO_UI_PORT": str(self.server.server_port)}
        env_file.write_text("\n".join(f"{name}={shlex.quote(value)}" for name, value in busy_env.items()) + "\n")
        result = subprocess.run([shutil.which("bash"), str(extracted / "run.sh"), str(env_file), "--check"],
                                cwd=self.bundle, env={"PATH": str(tools)}, capture_output=True, text=True, timeout=10)
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("Cannot bind the local port", result.stderr)
        # The packaged Kubernetes collector also works without DANTE or npm.
        fake_kubectl = self.bundle / "fake kubectl.py"
        fake_kubectl.write_text("print('{\"items\": []}')\n")
        kube_env = {**self.env, "NICO_K8S_MODE": "local", "NICO_K8S_KUBECONFIG": "/test/config",
                    "NICO_K8S_COMMAND": shlex.join([sys.executable, str(fake_kubectl)])}
        env_file.write_text("\n".join(f"{name}={shlex.quote(value)}" for name, value in kube_env.items()) + "\n")
        result = subprocess.run([shutil.which("bash"), str(extracted / "run.sh"), str(env_file), "--check"],
                                cwd=self.bundle, env={"PATH": str(tools)}, capture_output=True, text=True, timeout=10)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(result.stdout.count("0 records OK"), 5)
        # No-argument launch discovers demo.env beside the script, regardless of
        # cwd or stale exports. Relative secret paths follow the config file.
        (extracted / "client-secret").write_text(self.env["NICO_CLIENT_SECRET"])
        file_env = {**self.env, "NICO_CLIENT_SECRET": "", "NICO_CLIENT_SECRET_FILE": "./client-secret"}
        (extracted / "demo.env").write_text("\n".join(f"{name}={shlex.quote(value)}" for name, value in file_env.items()) + "\n")
        result = subprocess.run([shutil.which("bash"), str(extracted / "run.sh"), "--check"], cwd=self.bundle,
                                env={"PATH": str(tools), "NICO_TOKEN_URL": "http://invalid.invalid/token",
                                     "NICO_VM_MODE": "local", "NICO_PYTHON": "/missing/python"},
                                capture_output=True, text=True, timeout=10)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(self.backend.token_requests[-1]["client_secret"], [self.env["NICO_CLIENT_SECRET"]])
        (extracted / "demo.env").unlink()
        result = subprocess.run([shutil.which("bash"), str(extracted / "run.sh"), "--check"], cwd=self.bundle,
                                env={"PATH": str(tools), **self.env}, capture_output=True, text=True, timeout=10)
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("Missing configuration", result.stderr)


if __name__ == "__main__":
    unittest.main()
