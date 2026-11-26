# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Exercise bounded transient retries without real registry access or sleeps."""
import contextlib
import hashlib
import importlib.util
import io
import json
import os
from pathlib import Path
import signal
import subprocess
import sys
import tempfile
import unittest
from unittest import mock

ROOT = Path(__file__).resolve().parents[1]
SPEC = importlib.util.spec_from_file_location("registry_retry", ROOT / "registry-retry.py")
RETRY = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(RETRY)
COMMAND = ["oras", "manifest", "fetch", "--output", "-", "nvcr.io/example/team/image:version"]


class RegistryRetryTests(unittest.TestCase):
    def setUp(self):
        self.environ = mock.patch.dict(os.environ, {"DSX_REGISTRY_RETRY_ACTIVE": ""})
        self.environ.start()
        self.addCleanup(self.environ.stop)

    def test_classifies_explicit_status_and_transport_without_tag_false_positives(self):
        for message in ("HTTP/2 502 Bad Gateway", "status code: 500", "HTTP status 429", "HTTP status code: 504",
                        "unexpected status from HEAD request to https://nvcr.io/v2/path: 503 Service Unavailable",
                        "failed to authorize: failed to fetch anonymous token: 502 Bad Gateway", "408 Request Timeout",
                        "connection reset by peer", "connection refused", "context deadline exceeded", "TLS handshake timeout",
                        "temporary failure in name resolution", "server misbehaving", "network is unreachable",
                        "unexpected EOF", "read body: EOF", "503 Service Unavailable: manifest unknown",
                        "unexpected EOF; manifest unknown"):
            self.assertTrue(RETRY.transient(message), message)
        for message in ("tag nvcr.io/example/image:503 not found", "image nvcr.io/example/status:503 does not exist", "lookup nvcr.io: no such host", "HTTP 404: timeout",
                        "401 Unauthorized", "403 Forbidden", "manifest unknown", "HTTP 502: digest mismatch",
                        "x509 certificate validation failed: timeout", "context canceled", "context cancelled",
                        "invalid reference format", "unknown flag: --timeout", "status code: 400", "HTTP/1.1 501"):
            self.assertFalse(RETRY.transient(message), message)

    def test_only_registry_operations_with_actual_ngc_references_are_eligible(self):
        for command in (COMMAND, ["oras", "manifest", "push", "nvcr.io/example/image:bundle", "index.json"],
                        ["docker", "pull", "nvcr.io/example/image:v1"],
                        ["oras", "tag", "--registry-config", "/scoped/auth", "nvcr.io/example/image@sha256:" + "a" * 64, "bundle-new"],
                        ["docker", "--config", "/scoped", "login", "nvcr.io", "--password-stdin"],
                        ["helm", "push", "chart.tgz", "oci://nvcr.io/example/team"],
                        ["helm", "registry", "login", "nvcr.io"],
                        ["skopeo", "--override-os", "linux", "--override-arch", "arm64", "copy", "docker://nvcr.io/image:v1", "docker://localhost:5000/image:v1"]):
            self.assertTrue(RETRY.ngc_operation(command), command)
        for command in (["helm", "upgrade", "example", "oci://nvcr.io/example/chart"],
                        ["docker", "build", "--tag", "nvcr.io/example/image:v1", "."],
                        ["docker", "run", "nvcr.io/example/image:v1", "pull"],
                        ["git", "clone", "nvcr.io/project"], ["vm", "image", "push", "disk", "nvcr.io/example/disk:v1"],
                        ["docker", "pull", "example.com/nvcr.io/image:v1"], ["docker", "pull", "nvcr.io.other/image:v1"],
                        ["skopeo", "inspect", "docker://localhost:5000/image:v1"]):
            self.assertFalse(RETRY.ngc_operation(command), command)

    def test_manifest_tag_retries_transient_failures_but_not_authentication(self):
        command = ["oras", "tag", "nvcr.io/example/image@sha256:" + "a" * 64, "bundle-new"]
        for message, attempts in ((b"HTTP 503", 2), (b"HTTP 401 Unauthorized", 1)):
            runner = mock.Mock(side_effect=[subprocess.CompletedProcess(command, 1, b"", message),
                                           subprocess.CompletedProcess(command, 0, b"", b"")])
            with contextlib.redirect_stderr(io.StringIO()):
                result = RETRY.run(command, runner=runner, sleep=lambda _: None, capture_output=True)
            self.assertEqual(runner.call_count, attempts)
            self.assertEqual(result.returncode, 0 if attempts == 2 else 1)

    def test_recovery_preserves_manifest_bytes_and_final_diagnostics(self):
        payload = b'{"schemaVersion":2,"bytes":"\\u00e9"}\n'
        runner = mock.Mock(side_effect=[subprocess.CompletedProcess(COMMAND, 1, b"partial", b"HTTP 503"),
                                       subprocess.CompletedProcess(COMMAND, 0, payload, b"final warning")])
        sleep = mock.Mock()
        with contextlib.redirect_stderr(io.StringIO()) as logs:
            result = RETRY.run(COMMAND, runner=runner, sleep=sleep, capture_output=True, check=True)
        self.assertEqual((result.stdout, result.stderr), (payload, b"final warning"))
        self.assertEqual(runner.call_count, 2)
        sleep.assert_called_once_with(2)
        self.assertNotIn("nvcr.io/example", logs.getvalue())
        self.assertEqual(runner.call_args.kwargs["env"]["DSX_REGISTRY_RETRY_ACTIVE"], "1")

    def test_exhaustion_preserves_returncode_output_and_check_exception(self):
        for check in (False, True):
            runner = mock.Mock(return_value=subprocess.CompletedProcess(COMMAND, 17, b"output", b"HTTP 502"))
            sleep = mock.Mock()
            with contextlib.redirect_stderr(io.StringIO()):
                if check:
                    with self.assertRaises(subprocess.CalledProcessError) as raised:
                        RETRY.run(COMMAND, runner=runner, sleep=sleep, capture_output=True, check=True)
                    self.assertEqual((raised.exception.returncode, raised.exception.stdout, raised.exception.stderr), (17, b"output", b"HTTP 502"))
                else:
                    self.assertEqual(RETRY.run(COMMAND, runner=runner, sleep=sleep, capture_output=True).returncode, 17)
            self.assertEqual(runner.call_count, 5)
            self.assertEqual(sleep.call_args_list, [mock.call(delay) for delay in (2, 4, 8, 16)])

    def test_missing_denied_and_signaled_commands_never_retry(self):
        for status, message in ((1, b"HTTP 404: manifest unknown"), (1, b"HTTP 401: timeout"),
                                (1, b"digest mismatch: HTTP 502"), (-signal.SIGTERM, b"HTTP 502"), (130, b"HTTP 503")):
            runner = mock.Mock(return_value=subprocess.CompletedProcess(COMMAND, status, b"", message))
            sleep = mock.Mock()
            self.assertEqual(RETRY.run(COMMAND, runner=runner, sleep=sleep, capture_output=True).returncode, status)
            self.assertEqual(runner.call_count, 1)
            sleep.assert_not_called()

    def test_interrupted_backoff_stops_without_another_registry_attempt(self):
        runner = mock.Mock(return_value=subprocess.CompletedProcess(COMMAND, 1, b"", b"HTTP 503"))
        with contextlib.redirect_stderr(io.StringIO()), self.assertRaises(KeyboardInterrupt):
            RETRY.run(COMMAND, runner=runner, sleep=mock.Mock(side_effect=KeyboardInterrupt), capture_output=True)
        self.assertEqual(runner.call_count, 1)

    def test_login_replays_secret_input_without_logging_it_or_argv(self):
        command = ["docker", "login", "nvcr.io", "--username", "private-user", "--password-stdin"]
        calls = []
        secret = b"private-test-key\n"

        def runner(args, **kwargs):
            calls.append((args, kwargs))
            kwargs["stderr"].write(b"HTTP 503\n" if len(calls) < 3 else b"login succeeded\n")
            return subprocess.CompletedProcess(args, 1 if len(calls) < 3 else 0)

        with contextlib.redirect_stderr(io.StringIO()) as logs:
            result = RETRY.run(command, input=secret, runner=runner, sleep=lambda delay: None)
        self.assertEqual(result.returncode, 0)
        self.assertEqual(len(calls), 3)
        self.assertTrue(all(kwargs["input"] == secret for _, kwargs in calls))
        self.assertTrue(all("stdout" not in kwargs and "capture_output" not in kwargs for _, kwargs in calls))
        self.assertNotIn("private-test-key", logs.getvalue())
        self.assertNotIn("private-user", logs.getvalue())

    def test_nested_shim_shares_the_outer_five_attempt_budget(self):
        leaf = mock.Mock(return_value=subprocess.CompletedProcess(COMMAND, 1, b"", b"HTTP 502"))

        def shim(args, **kwargs):
            with mock.patch.dict(os.environ, kwargs["env"]):
                return RETRY.run(args, runner=leaf, sleep=mock.Mock(side_effect=AssertionError("nested sleep")), capture_output=True)

        sleep = mock.Mock()
        with contextlib.redirect_stderr(io.StringIO()):
            RETRY.run(COMMAND, runner=shim, sleep=sleep, capture_output=True)
        self.assertEqual(leaf.call_count, 5)
        self.assertEqual(sleep.call_count, 4)

    def test_cli_passthrough_executes_non_registry_helm_unchanged(self):
        command = ["helm", "upgrade", "site", "oci://nvcr.io/example/chart", "--wait"]
        with mock.patch.object(sys, "argv", ["registry-retry.py", "--passthrough", *command]), mock.patch.object(RETRY.os, "execvp", side_effect=SystemExit(23)) as execute, mock.patch.object(RETRY, "run") as retry:
            with self.assertRaises(SystemExit) as raised:
                RETRY.main()
            self.assertEqual(raised.exception.code, 23)
            execute.assert_called_once_with(command[0], command)
            retry.assert_not_called()

    def test_cli_preserves_uncatchable_child_signal(self):
        with tempfile.TemporaryDirectory() as temporary:
            binary = Path(temporary) / "docker"
            binary.write_text("#!/bin/sh\nkill -KILL $$\n")
            binary.chmod(0o755)
            result = subprocess.run([sys.executable, str(ROOT / "registry-retry.py"), str(binary),
                                     "pull", "nvcr.io/example/image:v1"], capture_output=True)
            self.assertEqual(result.returncode, -signal.SIGKILL, result.stderr)
            self.assertNotIn(b"Traceback", result.stderr)
            self.assertNotIn(b"retry", result.stderr)

    def test_real_streamed_stdout_remains_available_without_capture(self):
        with tempfile.TemporaryDirectory() as temporary:
            binary = Path(temporary) / "docker"
            binary.write_text("#!/bin/sh\nprintf raw-output\nprintf diagnostic >&2\n")
            binary.chmod(0o755)
            with tempfile.TemporaryFile() as output, contextlib.redirect_stderr(io.StringIO()) as errors:
                result = RETRY.run([str(binary), "pull", "nvcr.io/example/image:v1"], stdout=output)
                output.seek(0)
                self.assertEqual(output.read(), b"raw-output")
                self.assertEqual(errors.getvalue(), "diagnostic")
                self.assertEqual(result.stderr, b"diagnostic")


class RegistryIntegrationTests(unittest.TestCase):
    def load(self, filename):
        spec = importlib.util.spec_from_file_location("retry_test_" + filename, ROOT / filename)
        module = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(module)
        return module

    def test_vmctl_manifest_recovers_then_hashes_exact_returned_bytes(self):
        module = self.load("vmctl-artifacts.py")
        raw = b'{"schemaVersion":2}'
        failed = subprocess.CompletedProcess(COMMAND, 1, b"", b"failed to authorize: status code: 503")
        success = subprocess.CompletedProcess(COMMAND, 0, raw, b"")
        with mock.patch.object(module.subprocess, "run", side_effect=[failed, success]) as run, mock.patch.object(module.RETRY.time, "sleep") as sleep, contextlib.redirect_stderr(io.StringIO()):
            self.assertEqual(module.Registry("/scoped/auth.json").resolve(COMMAND[-1]), "sha256:" + hashlib.sha256(raw).hexdigest())
            self.assertEqual(run.call_count, 2)
            sleep.assert_called_once_with(2)

    def test_exhausted_errors_never_become_native_or_chart_cache_misses(self):
        for filename in ("docker-native-cache.py", "bundle-charts.py"):
            module = self.load(filename)
            for message in ("503 Service Unavailable: manifest unknown", "unexpected EOF: manifest unknown", "context canceled: manifest unknown"):
                with self.subTest(module=filename, message=message), tempfile.TemporaryDirectory() as temporary:
                    auth = Path(temporary) / "auth.json"
                    auth.write_text("{}")
                    chart = filename == "bundle-charts.py"
                    failure = subprocess.CompletedProcess(COMMAND, 1, b"", message.encode())
                    with mock.patch.object(module.subprocess, "run", return_value=failure) as run, mock.patch.object(module.RETRY.time, "sleep"), contextlib.redirect_stderr(io.StringIO()):
                        registry = module.Registry(auth)
                        with self.assertRaises(RuntimeError):
                            registry.inspect(COMMAND[-1]) if chart else registry._inspect(COMMAND[-1])
                        self.assertEqual(run.call_count, 1 if "canceled" in message else 5)

    def test_native_retry_then_confirmed_missing_keeps_only_final_diagnostics(self):
        module = self.load("docker-native-cache.py")
        with tempfile.TemporaryDirectory() as temporary:
            auth = Path(temporary) / "auth.json"
            auth.write_text("{}")
            responses = [subprocess.CompletedProcess(COMMAND, 1, b"", b"HTTP 503"),
                         subprocess.CompletedProcess(COMMAND, 1, b"", b"HTTP 404: manifest unknown")]
            with mock.patch.object(module.subprocess, "run", side_effect=responses) as run, mock.patch.object(module.RETRY.time, "sleep"), contextlib.redirect_stderr(io.StringIO()):
                self.assertIsNone(module.Registry(auth)._inspect(COMMAND[-1]))
                self.assertEqual(run.call_count, 2)

    def test_signaled_manifest_lookup_is_never_a_cache_miss(self):
        for filename in ("docker-native-cache.py", "vmctl-artifacts.py"):
            module = self.load(filename)
            for status in (-signal.SIGTERM, -signal.SIGKILL, 130, 143):
                with self.subTest(module=filename, status=status), tempfile.TemporaryDirectory() as temporary:
                    auth = Path(temporary) / "auth.json"
                    auth.write_text("{}")
                    if filename == "vmctl-artifacts.py":
                        message = f'Error: failed to fetch the content of "{COMMAND[-1]}": {COMMAND[-1]}: not found'
                    else:
                        message = "manifest unknown"
                    failure = subprocess.CompletedProcess(COMMAND, status, b"", message.encode())
                    with mock.patch.object(module.subprocess, "run", return_value=failure) as run, mock.patch.object(module.RETRY.time, "sleep") as sleep:
                        registry = module.Registry(auth)
                        with self.assertRaises(RuntimeError):
                            registry.resolve(COMMAND[-1]) if filename == "vmctl-artifacts.py" else registry._inspect(COMMAND[-1])
                        run.assert_called_once()
                        sleep.assert_not_called()

    def test_copied_native_docker_wrapper_can_load_adjacent_retry_helper(self):
        with tempfile.TemporaryDirectory() as temporary:
            directory = Path(temporary)
            for source, target in (("docker-native-cache.py", "docker"), ("registry-retry.py", "registry-retry.py")):
                (directory / target).write_bytes((ROOT / source).read_bytes())
            result = subprocess.run([sys.executable, str(directory / "docker"), "version"],
                                    env=dict(os.environ, DSX_REAL_DOCKER="/usr/bin/true"), capture_output=True)
            self.assertEqual(result.returncode, 0, result.stderr)


if __name__ == "__main__":
    unittest.main()
