# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

import concurrent.futures
import http.client
import json
import os
from pathlib import Path
import shlex
import sys
import tempfile
import threading
import time
import unittest
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parent.parent / "portable"))
import kubernetes
import server


FIXTURE = {"items": [{
    "metadata": {"name": "example", "namespace": "nico", "uid": "uid-1",
                 "labels": {"app": "example"}, "annotations": {"secret": "private"},
                 "ownerReferences": [{"kind": "ReplicaSet", "name": "example-abc"}]},
    "spec": {"replicas": 2, "selector": {"matchLabels": {"app": "example"}},
             "containers": [{"env": [{"name": "PASSWORD", "value": "private"}]}],
             "volumes": [{"secret": {"secretName": "private"}}]},
    "status": {"readyReplicas": 2, "containerStatuses": [{"name": "main", "restartCount": 3,
                                                           "containerID": "private"}]},
}]}


class KubernetesTests(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory(prefix="kubernetes demo test ")
        self.root = Path(self.tmp.name)
        (self.root / "web").mkdir()
        (self.root / "web/index.html").write_text("test")
        self.fixture = self.root / "fixture.json"
        self.fixture.write_text(json.dumps(FIXTURE))
        self.record = self.root / "record.json"
        self.command = self.root / "fake kubectl.py"
        self.command.write_text(
            "import json, os, pathlib, sys\n"
            f"pathlib.Path({str(self.record)!r}).write_text(json.dumps({{'argv':sys.argv[1:], 'private_env':"
            "[k for k in os.environ if k.startswith('NICO_') or k == 'KUBECONFIG']}))\n"
            f"print(pathlib.Path({str(self.fixture)!r}).read_text())\n")
        self.env = {"NICO_K8S_MODE": "local", "NICO_K8S_COMMAND": shlex.join([sys.executable, str(self.command)]),
                    "NICO_K8S_KUBECONFIG": "/config with spaces/config", "NICO_K8S_CONTEXT": "demo context",
                    "NICO_K8S_CACHE_SECONDS": "0"}
        self.api = "apis/apps/v1/deployments"

    def tearDown(self):
        self.tmp.cleanup()

    def client(self, changes=None, timeout=3):
        return kubernetes.Client(kubernetes.Settings({**self.env, **(changes or {})}, timeout))

    def test_local_exec_preserves_arguments_strips_credentials_and_filters_payload(self):
        with patch.dict(os.environ, {"NICO_CLIENT_SECRET": "private", "KUBECONFIG": "/wrong"}):
            payload = self.client().get(self.api)
        self.assertNotIn(b"private", payload)
        item = json.loads(payload)["items"][0]
        self.assertEqual(item["status"]["readyReplicas"], 2)
        self.assertEqual(item["spec"]["selector"], {"matchLabels": {"app": "example"}})
        record = json.loads(self.record.read_text())
        self.assertEqual(record["private_env"], [])
        self.assertEqual(record["argv"], ["--kubeconfig=/config with spaces/config", "--context=demo context",
                                          "--request-timeout=3s", "get", "deployments.apps",
                                          "--all-namespaces", "--output=json"])
        pod = json.loads(self.client().get("api/v1/pods"))["items"][0]
        self.assertEqual(pod["status"]["containerStatuses"], [{"name": "main", "restartCount": 3}])
        self.assertEqual(pod["metadata"]["ownerReferences"][0]["kind"], "ReplicaSet")

    def test_ssh_and_vm_prefix_are_configurable_and_quoted(self):
        changes = {"NICO_K8S_MODE": "ssh", "NICO_K8S_HOST": "demo@arbitrary-host",
                   "NICO_K8S_PROXY_JUMP": "jump-a,jump-b",
                   "NICO_K8S_COMMAND": "'/opt/vm helper' shell 'arbitrary VM;literal' -- kubectl"}
        settings = self.client(changes).settings
        args = settings.argv("pods")
        self.assertEqual(args[:2], ["ssh", "-T"])
        self.assertIn("BatchMode=yes", args)
        self.assertIn("StrictHostKeyChecking=yes", args)
        self.assertEqual(args[-4:-1], ["-J", "jump-a,jump-b", "demo@arbitrary-host"])
        inner = shlex.split(args[-1])
        self.assertEqual(inner[:5], ["/opt/vm helper", "shell", "arbitrary VM;literal", "--", "kubectl"])
        local = self.client({**changes, "NICO_K8S_MODE": "local"}).settings.argv("pods")
        self.assertEqual(local, inner)

    def test_invalid_configuration_and_disabled_defaults(self):
        for change in ({"NICO_K8S_MODE": "auto"}, {"NICO_K8S_KUBECONFIG": ""},
                       {"NICO_K8S_COMMAND": ""}, {"NICO_K8S_COMMAND": "'broken"},
                       {"NICO_K8S_MODE": "ssh", "NICO_K8S_HOST": "-option"},
                       {"NICO_K8S_MODE": "ssh", "NICO_K8S_HOST": "host;command"},
                       {"NICO_K8S_MODE": "ssh", "NICO_K8S_HOST": "host", "NICO_K8S_PROXY_JUMP": "x y"},
                       {"NICO_K8S_CACHE_SECONDS": "nan"}, {"NICO_K8S_CACHE_SECONDS": "301"},
                       {"NICO_K8S_CONTEXT": "a\nb"}):
            with self.subTest(change=change), self.assertRaises(ValueError):
                self.client(change)
        disabled = kubernetes.Client(kubernetes.Settings({}, 3))
        with self.assertRaises(kubernetes.KubernetesError) as raised:
            disabled.get(self.api)
        self.assertEqual(raised.exception.status, 503)

    def test_cache_coalesces_requests_and_expired_failure_does_not_return_stale_success(self):
        client = self.client({"NICO_K8S_CACHE_SECONDS": "10"})
        with patch.object(kubernetes, "run_command", return_value=json.dumps(FIXTURE).encode()) as run:
            with concurrent.futures.ThreadPoolExecutor(max_workers=8) as pool:
                payloads = list(pool.map(lambda _: client.get(self.api), range(16)))
            self.assertEqual(run.call_count, 1)
            self.assertTrue(all(payload == payloads[0] for payload in payloads))
            client.cache[self.api] = (0, payloads[0])
            run.side_effect = kubernetes.KubernetesError("Unavailable")
            with self.assertRaisesRegex(kubernetes.KubernetesError, "Deployment: Unavailable"):
                client.get(self.api)

    def test_command_timeout_output_limit_and_failures_do_not_leak_stderr(self):
        started = time.monotonic()
        with self.assertRaises(kubernetes.KubernetesError) as raised:
            kubernetes.run_command([sys.executable, "-c", "import time; time.sleep(10)"], .1)
        self.assertEqual(raised.exception.status, 504)
        self.assertLess(time.monotonic() - started, 2)
        with patch.object(kubernetes, "MAX_OUTPUT", 100), self.assertRaisesRegex(kubernetes.KubernetesError, "exceeded"):
            kubernetes.run_command([sys.executable, "-c", "print('x'*1000)"], 3)
        with self.assertRaises(kubernetes.KubernetesError) as raised:
            kubernetes.run_command([sys.executable, "-c", "import sys; print('private',file=sys.stderr); sys.exit(1)"], 3)
        self.assertNotIn("private", str(raised.exception))
        with self.assertRaisesRegex(kubernetes.KubernetesError, "Cannot start"):
            kubernetes.run_command(["/missing-kubectl"], 3)

    def test_invalid_or_truncated_json_is_not_presented_as_empty_success(self):
        for raw in (b"banner\n{}", b'{}', b'{"items":null}', b'{"items":[null]}',
                    b'{"items":[],"metadata":{"continue":"next-page"}}'):
            with self.subTest(raw=raw), self.assertRaises(kubernetes.KubernetesError):
                kubernetes.workload_status(raw, "Pod")
        self.assertEqual(json.loads(kubernetes.workload_status(b'{"items":[]}', "Pod"))["items"], [])

    def test_http_only_exposes_fixed_read_only_collections_and_private_config_stays_server_side(self):
        env = {**self.env, "NICO_REST_URL": "http://127.0.0.1:1/", "NICO_TOKEN_URL": "http://127.0.0.1:1/token",
               "NICO_ORGANIZATION": "demo", "NICO_CLIENT_ID": "demo", "NICO_CLIENT_SECRET": "private"}
        httpd = server.DemoServer(server.Settings(env, self.root), ("127.0.0.1", 0))
        worker = threading.Thread(target=httpd.serve_forever, daemon=True)
        worker.start()
        def request(path, method="GET", headers=None):
            connection = http.client.HTTPConnection("127.0.0.1", httpd.server_port, timeout=5)
            connection.request(method, path, headers=headers or {})
            response = connection.getresponse()
            result = response.status, response.read()
            connection.close()
            return result
        try:
            for path in kubernetes.COLLECTIONS:
                status, payload = request(kubernetes.PROXY_PATH + path,
                                          headers={"Authorization": "Bearer private", "Cookie": "private"})
                self.assertEqual(status, 200)
                self.assertEqual(len(json.loads(payload)["items"]), 1)
            self.assertEqual(request(kubernetes.PROXY_PATH + self.api, "HEAD"), (200, b""))
            for path in ("api/v1/secrets", "api/v1/pods/a/exec", "api/v1/pods/a/log", self.api + "?watch=true"):
                self.assertEqual(request(kubernetes.PROXY_PATH + path)[0], 403)
            for method in ("POST", "PUT", "PATCH", "DELETE"):
                self.assertEqual(request(kubernetes.PROXY_PATH + self.api, method,
                                         {"Origin": f"http://127.0.0.1:{httpd.server_port}", "Content-Type": "application/json"})[0], 405)
            self.assertEqual(request(kubernetes.PROXY_PATH + "../secrets")[0], 400)
            self.assertEqual(request(kubernetes.PROXY_PATH + self.api, headers={"Origin": "http://evil.invalid"})[0], 403)
            config = request("/config.js")[1]
            self.assertIn(b'"kubernetesStatusEnabled": true', config)
            for private in (b"private", b"config with spaces", b"demo context", b"fake kubectl"):
                self.assertNotIn(private, config)
            # A failed collection must not prevent a different kind succeeding.
            self.fixture.write_text("invalid")
            self.assertEqual(request(kubernetes.PROXY_PATH + self.api)[0], 502)
            self.fixture.write_text(json.dumps(FIXTURE))
            self.assertEqual(request(kubernetes.PROXY_PATH + "api/v1/pods")[0], 200)
        finally:
            httpd.shutdown()
            httpd.server_close()
            worker.join()


if __name__ == "__main__":
    unittest.main()
