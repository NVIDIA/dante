# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Exercise uncapped stages and real process-group cleanup without GitHub APIs."""

import importlib.util
import os
from pathlib import Path
import signal
import subprocess
import sys
import tempfile
import time
import unittest

import yaml


ROOT = Path(__file__).resolve().parents[1]
SPEC = importlib.util.spec_from_file_location("run_stage", ROOT / "run-stage.py")
STAGE = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(STAGE)


class RunStageTests(unittest.TestCase):
    def test_workflow_has_independent_job_timeouts_without_a_deadline_monitor(self):
        text = (ROOT.parents[1] / ".github/workflows/dante-dsx-bundle.yml").read_text()
        workflow = yaml.safe_load(text)
        dispatch = workflow.get("on", workflow.get(True))["workflow_dispatch"]
        self.assertEqual(dispatch["inputs"]["timeout_minutes"]["default"], "1440")
        self.assertNotIn("deadline", workflow["jobs"])
        for name in ("native-amd64", "images", "vm-images-arm64", "vm-images-amd64", "charts", "vmctl"):
            self.assertEqual(workflow["jobs"][name]["timeout-minutes"], "${{ fromJSON(inputs.timeout_minutes) }}")
        self.assertEqual(workflow["jobs"]["prepare"]["timeout-minutes"], 15)
        self.assertEqual(workflow["jobs"]["bundle"]["timeout-minutes"], 30)
        for obsolete in ("run-budget.py", "DSX_RUN_DEADLINE", "actions: write"):
            self.assertNotIn(obsolete, text)
        for name, job in workflow["jobs"].items():
            if name != "recover":
                self.assertNotIn("GH_TOKEN", yaml.safe_dump(job))
        self.assertEqual(workflow["jobs"]["recover"]["timeout-minutes"], 30)
        self.assertIn("run-stage.py --stage finalize -- bash", text)

    def command(self, source, grace=0.15, heartbeat=0.1, extra_env=None):
        script = "\n".join([
            "import importlib.util, sys",
            "spec=importlib.util.spec_from_file_location('stage', sys.argv[1])",
            "stage=importlib.util.module_from_spec(spec); spec.loader.exec_module(stage)",
            "sys.exit(stage.run_command([sys.executable, '-c', sys.argv[2]], 'test-stage', "
            f"grace={grace}, heartbeat={heartbeat}))",
        ])
        return subprocess.Popen([sys.executable, "-c", script, str(ROOT / "run-stage.py"), source],
                                text=True, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                                env={**os.environ, **(extra_env or {})})

    def test_real_child_stdout_stderr_and_failure_status_preserved(self):
        child = self.command("import sys; print('public stdout'); print('public stderr', file=sys.stderr); sys.exit(23)",
                             extra_env={"SENSITIVE_VALUE": "keep-this-private"})
        out, err = child.communicate(timeout=5)
        self.assertEqual(child.returncode, 23, out + err)
        self.assertIn("public stdout", out)
        self.assertIn("public stderr", err)
        self.assertNotIn("keep-this-private", out + err)

    def test_sequential_stages_ignore_expired_shared_deadline_and_need_no_github_token(self):
        source = "\n".join([
            "import importlib.util, sys",
            "spec=importlib.util.spec_from_file_location('stage', sys.argv[1])",
            "stage=importlib.util.module_from_spec(spec); spec.loader.exec_module(stage)",
            "for name in ('first','second'):",
            "    assert stage.run_command([sys.executable,'-c','import time; time.sleep(0.3)'], name, grace=0.05, heartbeat=0.1) == 0",
        ])
        environment = {**os.environ, "DSX_RUN_DEADLINE": "1", "DSX_RUN_STARTED_AT": "0", "DSX_RUN_ATTEMPT": "1",
                       "GITHUB_RUN_ATTEMPT": "2", "DSX_TIMEOUT": "1", "GITHUB_API_URL": "https://invalid.invalid", "GH_TOKEN": ""}
        result = subprocess.run([sys.executable, "-c", source, str(ROOT / "run-stage.py")], text=True,
                                capture_output=True, timeout=5, env=environment, check=False)
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        for stage in ("first", "second"):
            self.assertIn(stage + ": finished", result.stdout)
            self.assertIn(stage + ": running", result.stdout)
        self.assertNotIn("remaining", result.stdout)

    def test_cli_starts_without_budget_initialization(self):
        result = subprocess.run([sys.executable, str(ROOT / "run-stage.py"), "--stage", "cli", "--",
                                 sys.executable, "-c", "print('stage complete')"], text=True, capture_output=True,
                                timeout=5, env={**os.environ, "DSX_RUN_DEADLINE": "0", "GH_TOKEN": ""}, check=False)
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        self.assertIn("stage complete", result.stdout)

    def test_cancellation_kills_signal_ignoring_descendant(self):
        with tempfile.TemporaryDirectory() as temporary:
            pidfile = Path(temporary) / "pid"
            descendant = "import os,signal,time; from pathlib import Path; signal.signal(signal.SIGTERM,signal.SIG_IGN); Path(os.environ['PIDFILE']).write_text(str(os.getpid())); time.sleep(60)"
            source = "import subprocess,sys,time; subprocess.Popen([sys.executable,'-c'," + repr(descendant) + "]); time.sleep(60)"
            child = self.command(source, extra_env={"PIDFILE": str(pidfile)})
            try:
                end = time.monotonic() + 3
                while not pidfile.exists() and time.monotonic() < end:
                    time.sleep(0.01)
                self.assertTrue(pidfile.exists())
                child.terminate()
                out, err = child.communicate(timeout=5)
                self.assertEqual(child.returncode, 143, out + err)
                self.assertIn("cancellation received", err)
                self.assert_stopped(int(pidfile.read_text()))
            finally:
                if child.poll() is None:
                    child.kill()
                    child.communicate()

    def test_signal_exit_status_is_preserved(self):
        child = self.command("import os,signal; os.kill(os.getpid(),signal.SIGTERM)")
        out, err = child.communicate(timeout=5)
        self.assertEqual(child.returncode, 143, out + err)

    def test_successful_leader_does_not_leave_background_descendant(self):
        with tempfile.TemporaryDirectory() as temporary:
            pidfile = Path(temporary) / "pid"
            descendant = "import os,time; from pathlib import Path; Path(os.environ['PIDFILE']).write_text(str(os.getpid())); time.sleep(60)"
            source = "\n".join(["import os,subprocess,sys,time", "from pathlib import Path",
                                  "subprocess.Popen([sys.executable,'-c'," + repr(descendant) + "])",
                                  "while not Path(os.environ['PIDFILE']).exists(): time.sleep(0.01)"])
            child = self.command(source, extra_env={"PIDFILE": str(pidfile)})
            out, err = child.communicate(timeout=5)
            self.assertEqual(child.returncode, 0, out + err)
            self.assert_stopped(int(pidfile.read_text()))

    def test_real_cancellation_propagates_and_stops_descendants(self):
        with tempfile.TemporaryDirectory() as temporary:
            ready, stopped = Path(temporary) / "ready", Path(temporary) / "stopped"
            source = "\n".join(["import os,signal,sys,time", "from pathlib import Path",
                                  "def stop(*_):", "    Path(os.environ['STOPPED']).touch()", "    sys.exit(0)",
                                  "signal.signal(signal.SIGTERM, stop)", "Path(os.environ['READY']).touch()", "time.sleep(60)"])
            child = self.command(source, extra_env={"READY": str(ready), "STOPPED": str(stopped)})
            try:
                end = time.monotonic() + 3
                while not ready.exists() and time.monotonic() < end:
                    time.sleep(0.01)
                self.assertTrue(ready.exists())
                child.terminate()
                out, err = child.communicate(timeout=5)
                self.assertEqual(child.returncode, 143, out + err)
                self.assertTrue(stopped.exists())
            finally:
                if child.poll() is None:
                    child.kill()
                    child.communicate()

    def assert_stopped(self, pid):
        # An orphan can briefly remain as a zombie until init reaps it; it must
        # no longer execute or hold the wrapper's output descriptors open.
        result = subprocess.run(["ps", "-p", str(pid), "-o", "stat="], text=True, capture_output=True, check=False)
        self.assertTrue(result.returncode != 0 or result.stdout.strip().startswith("Z"), result.stdout)


if __name__ == "__main__":
    unittest.main()
