# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Execute the documented raw login in an unrelated directory against fixtures."""

import base64
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
from pathlib import Path
import re
import shlex
import shutil
import socket
import subprocess
import sys
import tempfile
import threading
import unittest
from urllib.parse import parse_qs, urlencode


REFERENCE = Path(__file__).parents[1] / "skills/nico/references/raw-shell-auth.md"
TOKEN = "fixture-bearer'$(do-not-execute);&"
SECRET = "fixture secret +&=;\"'\n$(`do-not-execute`)\n"
CLIENT = "fixture client+&=id"


class LoginHandler(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def respond(self, status, body):
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.end_headers()
        self.wfile.write(json.dumps(body).encode())

    def do_POST(self):
        raw = self.rfile.read(int(self.headers["Content-Length"]))
        self.server.forms.append(raw)
        if self.server.token_status != 200:
            self.respond(self.server.token_status, {"private": TOKEN, "detail": SECRET})
        elif parse_qs(raw.decode()) != {"grant_type": ["client_credentials"],
                                       "client_id": [CLIENT], "client_secret": [SECRET]}:
            self.respond(401, {"detail": SECRET})
        else:
            self.respond(200, self.server.token_body)

    def do_GET(self):
        self.server.requests.append((self.path, self.headers.get("Authorization")))
        if self.server.metadata_status != 200:
            self.respond(self.server.metadata_status, {"private": TOKEN, "detail": SECRET})
        elif self.headers.get("Authorization") != "Bearer " + TOKEN:
            self.respond(401, {"private": TOKEN})
        else:
            self.respond(200, {"version": "fixture", "buildTime": "fixture-time",
                               "untrusted_echo": TOKEN, "client_secret": SECRET})


class InlineAuthTests(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory()
        self.addCleanup(self.temporary.cleanup)
        self.directory = Path(self.temporary.name)
        self.bin = self.directory / "bin"
        self.bin.mkdir()
        self.server = ThreadingHTTPServer(("127.0.0.1", 0), LoginHandler)
        self.server.token_status = self.server.metadata_status = 200
        self.server.token_body = {"access_token": TOKEN}
        self.server.forms = []
        self.server.requests = []
        thread = threading.Thread(target=self.server.serve_forever, daemon=True)
        thread.start()
        self.addCleanup(self.server.server_close)
        self.addCleanup(self.server.shutdown)
        self.base = "http://127.0.0.1:" + str(self.server.server_port) + "/gateway/prefix"
        self.settings = {
            "NICO_BASE_URL": self.base, "NICO_ORG": "test-org", "NICO_API_NAME": "custom-api",
            "NICO_KUBE_CONTEXT": "fixture-context", "NICO_KUBE_NAMESPACE": "fixture-namespace",
            "NICO_SECRET_NAME": "fixture-secret", "NICO_SECRET_KEY": "client-key",
            "NICO_CLIENT_ID": CLIENT, "NICO_TOKEN_URL": self.base + "/token",
        }
        self.secret_file = self.directory / "secret.json"
        self.secret_file.write_text(json.dumps({"data": {"client-key": base64.b64encode(SECRET.encode()).decode()}}))
        self.argv_file = self.directory / "argv.jsonl"
        self.env = {
            "PATH": str(self.bin) + ":/usr/bin:/bin", "HOME": str(self.directory), "LC_ALL": "C.UTF-8",
            "FIXTURE_SECRET": str(self.secret_file), "FIXTURE_ARGV": str(self.argv_file),
        }
        self.write_executable("kubectl", """
import json, os, pathlib, sys
with open(os.environ['FIXTURE_ARGV'], 'a') as stream:
    stream.write(json.dumps(['kubectl', *sys.argv[1:]]) + '\\n')
sys.stdout.write(pathlib.Path(os.environ['FIXTURE_SECRET']).read_text())
""")
        # Observe actual curl argv while retaining its real HTTP behavior.
        self.write_executable("curl", """
import json, os, sys
with open(os.environ['FIXTURE_ARGV'], 'a') as stream:
    stream.write(json.dumps(['curl', *sys.argv[1:]]) + '\\n')
os.execv(""" + repr(shutil.which("curl")) + ", ['curl', *sys.argv[1:]])\n")

    def write_executable(self, name, body):
        path = self.bin / name
        path.write_text("#!" + sys.executable + "\n" + body)
        path.chmod(0o700)

    def run_example(self):
        # Execute the actual reference block, changing only its example settings
        # and adding a dependent command at the end to observe fail-stop behavior.
        code = REFERENCE.read_text().split("```bash\n", 1)[1].split("\n```", 1)[0]
        for name, value in self.settings.items():
            code, count = re.subn(r"(?m)^  " + name + r"=.*$",
                                  lambda match: "  " + name + "=" + shlex.quote(value), code)
            self.assertEqual(1, count, name)
        beginning, ending = code.rsplit("\n)", 1)
        code = beginning + "\n  printf '%s\\n' 'DEPENDENT_OK'\n)" + ending
        return subprocess.run(["bash", "--noprofile", "--norc", "-x"], input=code,
                              cwd=self.directory, env=self.env, capture_output=True,
                              text=True, timeout=30)

    def assert_private(self, result):
        output = result.stdout + result.stderr
        recorded = self.argv_file.read_text().splitlines() if self.argv_file.exists() else []
        argv = "\n".join(argument for line in recorded for argument in json.loads(line))
        for private in (TOKEN, SECRET, urlencode({"client_secret": SECRET})):
            self.assertNotIn(private, output)
            self.assertNotIn(private, argv)
        self.assertNotIn("do-not-execute: command not found", result.stderr)

    def assert_stopped(self, result):
        self.assertNotEqual(0, result.returncode, result.stdout + result.stderr)
        self.assertNotIn("DEPENDENT_OK", result.stdout)
        self.assert_private(result)

    def test_exact_form_bytes_and_header_work_from_unrelated_directory(self):
        result = self.run_example()
        self.assertEqual(0, result.returncode, result.stderr)
        expected = urlencode({"grant_type": "client_credentials", "client_id": CLIENT,
                              "client_secret": SECRET}).encode()
        self.assertEqual([expected], self.server.forms)
        self.assertFalse(expected.endswith(b"\n"))
        self.assertEqual([("/gateway/prefix/v2/org/test-org/custom-api/metadata", "Bearer " + TOKEN)],
                         self.server.requests)
        self.assertEqual({"version": "fixture", "buildTime": "fixture-time"},
                         json.loads(result.stdout.removesuffix("DEPENDENT_OK\n")))
        self.assertTrue(result.stdout.endswith("DEPENDENT_OK\n"))
        argv = [json.loads(line) for line in self.argv_file.read_text().splitlines()]
        self.assertEqual(["kubectl", "--context", "fixture-context", "--namespace", "fixture-namespace",
                          "get", "secret", "fixture-secret", "-o", "json", "--request-timeout=15s"], argv[0])
        self.assertEqual({"bin", "secret.json", "argv.jsonl"}, {p.name for p in self.directory.iterdir()})
        self.assert_private(result)

    def test_kubectl_failure_stops_before_auth_and_hides_private_error(self):
        self.write_executable("kubectl", "import sys\nprint(" + repr(SECRET) +
                              ")\nprint(" + repr(TOKEN) + ", file=sys.stderr)\nsys.exit(1)\n")
        result = self.run_example()
        self.assert_stopped(result)
        self.assertEqual([], self.server.forms)
        self.assertEqual([], self.server.requests)

    def test_missing_empty_or_invalid_secret_stops_before_auth(self):
        for body in ({"data": {}}, {"data": {"client-key": ""}},
                     {"data": {"client-key": "invalid!"}}):
            with self.subTest(body=body):
                self.secret_file.write_text(json.dumps(body))
                self.assert_stopped(self.run_example())
        self.assertEqual([], self.server.forms)
        self.assertEqual([], self.server.requests)

    def test_token_http_failure_stops_before_metadata_and_hides_response(self):
        self.server.token_status = 401
        self.assert_stopped(self.run_example())
        self.assertEqual(1, len(self.server.forms))
        self.assertEqual([], self.server.requests)

    def test_missing_empty_nonstring_or_multiline_token_stops_before_metadata(self):
        for body in ({}, {"access_token": ""}, {"access_token": None}, {"access_token": 123},
                     {"access_token": TOKEN + "\n"}, {"access_token": TOKEN + "\r"}):
            with self.subTest(body=body):
                self.server.token_body = body
                self.assert_stopped(self.run_example())
        self.assertEqual([], self.server.requests)

    @staticmethod
    def refused_url():
        with socket.socket() as closed:
            closed.bind(("127.0.0.1", 0))
            return "http://127.0.0.1:" + str(closed.getsockname()[1])

    def test_token_network_failure_stops_before_metadata(self):
        self.settings["NICO_TOKEN_URL"] = self.refused_url() + "/token"
        self.assert_stopped(self.run_example())
        self.assertEqual([], self.server.requests)

    def test_metadata_http_failure_stops_dependent_command_and_hides_response(self):
        self.server.metadata_status = 401
        self.assert_stopped(self.run_example())
        self.assertEqual(1, len(self.server.requests))

    def test_metadata_network_failure_stops_dependent_command(self):
        self.settings["NICO_BASE_URL"] = self.refused_url()
        self.assert_stopped(self.run_example())
        self.assertEqual(1, len(self.server.forms))
        self.assertEqual([], self.server.requests)


if __name__ == "__main__":
    unittest.main()
