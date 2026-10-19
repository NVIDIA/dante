# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Catch inaccessible private sources without rejecting fully cached bundles."""

import importlib.util
import json
import os
from pathlib import Path
import signal
import subprocess
import sys
import tempfile
import time
import unittest
from unittest import mock


spec = importlib.util.spec_from_file_location("source_preflight", Path(__file__).resolve().parents[1] / "source-preflight.py")
sources = importlib.util.module_from_spec(spec)
spec.loader.exec_module(sources)


class SourcePreflightTests(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.root = Path(temporary.name)
        (self.root / "reports").mkdir()
        self.identity = {"publisher_commit": "a" * 40, "workflow": "images-publish-all", "bundle_tag": "test-1"}
        (self.root / "reports/source.json").write_text(json.dumps(self.identity))
        self.repository = "ssh://git@source.example:12051/team/component.git"
        self.images = [{"key": "component", "canonical_reference": "nvcr.io/test/component:cached",
                        "platform": "linux/amd64", "source": {"Repository": self.repository}}]

    def run_preflight(self, **kwargs):
        (self.root / "reports/bundle-image-build-plan.json").write_text(json.dumps(dict(self.identity, images=self.images)))
        return sources.preflight(self.root, "auth.json", **kwargs)

    def test_cached_private_images_do_not_require_source_connectivity(self):
        inspect, access = mock.Mock(return_value=True), mock.Mock()
        report = self.run_preflight(inspect=inspect, access=access)
        self.assertTrue(report["complete"])
        self.assertEqual(report["sources"][0]["status"], "cached")
        access.assert_not_called()
        inspect.assert_called_once_with("nvcr.io/test/component:cached", "linux/amd64", {}, "auth.json")

    def test_uncached_sources_are_deduplicated_across_profiles(self):
        self.images.append(dict(self.images[0], key="another-profile"))
        access = mock.Mock()
        report = self.run_preflight(inspect=mock.Mock(return_value=False), access=access)
        access.assert_called_once_with(self.repository)
        self.assertEqual(report["sources"][0]["status"], "accessible")

    def test_cached_stratum_runtime_does_not_hide_missing_native_compiler(self):
        for architecture in ("arm64", "amd64"):
            with self.subTest(architecture=architecture):
                references = [f"nvcr.io/test/team/{key}:ma2-inputs-{architecture}"
                              for key in ("stratumsim", "stratumsim-rust-builder")]
                self.images = [{"key": key, "canonical_reference": reference,
                                "platform": "linux/" + architecture,
                                "source": {"Repository": self.repository}}
                               for key, reference in zip(("stratumsim", "stratumsim-rust-builder"), references)]
                inspect, access = mock.Mock(side_effect=[True, False]), mock.Mock()
                report = self.run_preflight(inspect=inspect, access=access)
                self.assertTrue(report["complete"])
                self.assertEqual(inspect.call_args_list, [mock.call(reference, "linux/" + architecture, {}, "auth.json")
                                                         for reference in references])
                access.assert_called_once_with(self.repository)

    def test_later_private_miss_is_checked_after_an_earlier_cache_hit(self):
        self.images.append(dict(self.images[0], canonical_reference="nvcr.io/test/component:missing"))
        access = mock.Mock(side_effect=sources.SourceAccessError("runner DNS failed"))
        with self.assertRaisesRegex(RuntimeError, "before starting component builds"):
            self.run_preflight(inspect=mock.Mock(side_effect=[True, False]), access=access)
        report = json.loads((self.root / "reports/source-preflight.json").read_text())
        self.assertFalse(report["complete"])
        self.assertEqual(report["sources"][0]["status"], "failed")
        self.assertEqual(report["sources"][0]["error"], "runner DNS failed")

    def test_registry_errors_fail_without_requesting_a_source_build(self):
        access = mock.Mock()
        with self.assertRaisesRegex(RuntimeError, "Registry cache metadata could not be verified") as failure:
            self.run_preflight(inspect=mock.Mock(side_effect=RuntimeError("registry denied: private-helper-value")), access=access)
        access.assert_not_called()
        self.assertNotIn("private-helper-value", str(failure.exception))
        self.assertNotIn("private-helper-value", (self.root / "reports/source-preflight.json").read_text())

    def test_unclassified_source_tool_errors_are_not_uploaded(self):
        for error in (RuntimeError("private-helper-value"), OSError("private-helper-value")):
            with self.subTest(error=type(error).__name__), self.assertRaisesRegex(RuntimeError, "SSH source access check failed") as failure:
                self.run_preflight(inspect=mock.Mock(return_value=False), access=mock.Mock(side_effect=error))
            self.assertNotIn("private-helper-value", str(failure.exception))
            self.assertNotIn("private-helper-value", (self.root / "reports/source-preflight.json").read_text())

    def test_public_sources_do_not_add_private_network_checks(self):
        self.images[0]["source"]["Repository"] = "https://github.com/example/component.git"
        inspect, access = mock.Mock(), mock.Mock()
        self.assertTrue(self.run_preflight(inspect=inspect, access=access)["complete"])
        inspect.assert_not_called()
        access.assert_not_called()

    def test_dns_error_is_actionable_without_recording_arbitrary_stderr(self):
        process = mock.Mock(returncode=128)
        process.communicate.return_value = (None, b"ssh: Could not resolve hostname source.example: Name or service not known\nprivate diagnostic")
        with mock.patch.object(sources.subprocess, "Popen", return_value=process) as launch:
            with self.assertRaisesRegex(RuntimeError, "runner DNS could not resolve") as failure:
                sources.check_access(self.repository)
        self.assertNotIn("private diagnostic", str(failure.exception))
        self.assertEqual(launch.call_args.args[0], ["git", "ls-remote", "--", self.repository, "HEAD"])
        self.assertTrue(launch.call_args.kwargs["start_new_session"])

    def test_source_timeout_terminates_git_and_ssh(self):
        process = mock.Mock(pid=1234)
        process.communicate.side_effect = [subprocess.TimeoutExpired("git", 90), (None, b"")]
        with mock.patch.object(sources.subprocess, "Popen", return_value=process), mock.patch.object(sources.os, "killpg") as kill:
            with self.assertRaisesRegex(RuntimeError, "timed out"):
                sources.check_access(self.repository)
        kill.assert_called_once_with(1234, sources.signal.SIGKILL)

    def test_real_cancellation_and_timeout_stop_detached_git_and_ssh(self):
        fake_git = self.root / "git"
        fake_git.write_text("#!" + sys.executable + "\n" + "\n".join([
            "import os, pathlib, signal, subprocess, sys, time",
            "signal.signal(signal.SIGTERM, signal.SIG_IGN)",
            "signal.signal(signal.SIGINT, signal.SIG_IGN)",
            "child = subprocess.Popen([sys.executable, '-c', 'import time; time.sleep(60)'])",
            "pidfile = pathlib.Path(os.environ['PREFLIGHT_CHILD_PIDS'])",
            "pidfile.with_suffix('.tmp').write_text(f'{os.getpid()} {child.pid}')",
            "pidfile.with_suffix('.tmp').replace(pidfile)",
            "time.sleep(60)",
        ]) + "\n")
        fake_git.chmod(0o755)
        driver = "\n".join([
            "import importlib.util, sys",
            "spec = importlib.util.spec_from_file_location('preflight', sys.argv[1])",
            "module = importlib.util.module_from_spec(spec); spec.loader.exec_module(module)",
            "try: module.check_access('ssh://git@source.example/repo', timeout=float(sys.argv[2]))",
            "except module.SourceAccessError as error: sys.exit(str(error))",
        ])
        for selected_signal in (signal.SIGTERM, signal.SIGINT, None):
            with self.subTest(signal=selected_signal):
                pidfile = self.root / "child-pids"
                pidfile.unlink(missing_ok=True)
                process = subprocess.Popen([sys.executable, "-c", driver, sources.__file__, "1" if selected_signal is None else "60"],
                                           stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True,
                                           start_new_session=True,
                                           env={**os.environ, "PATH": str(self.root) + os.pathsep + os.environ["PATH"],
                                                "PREFLIGHT_CHILD_PIDS": str(pidfile)})
                pids = []
                try:
                    started = time.monotonic()
                    while not pidfile.exists() and time.monotonic() - started < 5 and process.poll() is None:
                        time.sleep(0.01)
                    self.assertTrue(pidfile.exists(), "fake Git did not start its SSH child")
                    pids = [int(pid) for pid in pidfile.read_text().split()]
                    self.assertEqual(len(pids), 2)
                    if selected_signal is not None:
                        process.send_signal(selected_signal)
                    _, diagnostic = process.communicate(timeout=5)
                    self.assertEqual(process.returncode, 1 if selected_signal is None else 128 + selected_signal, diagnostic)
                    if selected_signal is None:
                        self.assertIn("SSH source access timed out", diagnostic)
                    # The direct Git child must be reaped before the helper exits.
                    state = subprocess.run(["ps", "-o", "stat=", "-p", str(pids[0])], capture_output=True, text=True, check=False)
                    self.assertIn(state.returncode, (0, 1), state.stderr)
                    self.assertEqual(state.stdout.strip(), "", "Git was not reaped")
                    stopped = False
                    for _ in range(100):
                        state = subprocess.run(["ps", "-o", "stat=", "-p", str(pids[1])], capture_output=True, text=True, check=False)
                        self.assertIn(state.returncode, (0, 1), state.stderr)
                        if not state.stdout.strip() or state.stdout.lstrip().startswith("Z"):
                            stopped = True
                            break
                        time.sleep(0.01)
                    self.assertTrue(stopped, "SSH child survived cleanup")
                finally:
                    if pids:
                        try:
                            os.killpg(pids[0], signal.SIGKILL)
                        except ProcessLookupError:
                            pass
                    if process.poll() is None:
                        process.kill()
                    process.communicate()

    def test_embedded_password_is_rejected_without_echoing_it(self):
        with self.assertRaisesRegex(ValueError, "no embedded password") as failure:
            sources.ssh_repository("ssh://git:private-value@source.example/repo")
        self.assertNotIn("private-value", str(failure.exception))


if __name__ == "__main__":
    unittest.main()
