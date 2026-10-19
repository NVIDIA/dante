# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Exercise shared deadlines and real process-group cleanup without GitHub jobs."""

from datetime import datetime, timezone
import importlib.util
import io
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

import yaml


ROOT = Path(__file__).resolve().parents[1]
SPEC = importlib.util.spec_from_file_location("run_budget", ROOT / "run-budget.py")
BUDGET = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(BUDGET)


def metadata(start, attempt=2):
    return {"id": 123, "run_attempt": attempt,
            "run_started_at": datetime.fromtimestamp(start, timezone.utc).isoformat()}


def environment(start=None):
    if start is None:
        start = time.time()
    return {**os.environ, "GITHUB_REPOSITORY": "NVIDIA/dante", "GITHUB_RUN_ID": "123",
            "GITHUB_RUN_ATTEMPT": "2", "DSX_RUN_ATTEMPT": "2", "GH_TOKEN": "not-a-real-token",
            "DSX_RUN_STARTED_AT": str(start), "DSX_RUN_DEADLINE": str(start + 60), "DSX_TIMEOUT": "60"}


class RunBudgetTests(unittest.TestCase):
    def test_current_attempt_start_controls_deadline_not_original_run_creation(self):
        response = metadata(2000)
        response["created_at"] = "1970-01-01T00:00:01Z"
        self.assertEqual(BUDGET.attempt_budget(response, 123, 2, "120"), (2000, 9200))
        self.assertEqual(BUDGET.attempt_budget(response, 123, 2, "360"), (2000, 23600))
        for changed in (dict(response, id=456), dict(response, run_attempt=1),
                        dict(response, run_started_at="invalid"), dict(response, run_started_at="2026-01-01T00:00:00")):
            with self.subTest(metadata=changed), self.assertRaises(ValueError):
                BUDGET.attempt_budget(changed, 123, 2, "60")

    def test_minute_input_is_bounded_and_strict(self):
        for accepted in ("1", "30", "60", "61", "100", "120", "121", "359", "360"):
            self.assertEqual(BUDGET.minutes(accepted), int(accepted))
        for rejected in ("0", "361", "600", "01", "0360", "1.5", " 360", "360\n", "1e1"):
            with self.subTest(value=rejected), self.assertRaisesRegex(ValueError, "1 to 360"):
                BUDGET.minutes(rejected)

    def test_workflow_default_and_monitor_support_the_full_shared_budget(self):
        workflow = yaml.safe_load((ROOT.parents[1] / ".github/workflows/dante-dsx-bundle.yml").read_text())
        dispatch = workflow.get("on", workflow.get(True))["workflow_dispatch"]
        default = dispatch["inputs"]["timeout_minutes"]["default"]
        self.assertEqual(default, "360")
        self.assertEqual(BUDGET.minutes(default), 360)
        monitor = workflow["jobs"]["deadline"]
        self.assertEqual(monitor["runs-on"], "ubuntu-24.04")
        self.assertEqual(monitor["timeout-minutes"], 360)

    def test_init_replaces_stale_deadline_on_rerun_and_exports_no_token(self):
        with tempfile.TemporaryDirectory() as temporary:
            output = Path(temporary) / "env"
            env = dict(environment(), GITHUB_ENV=str(output), DSX_RUN_ATTEMPT="1", DSX_RUN_DEADLINE="1")
            env.pop("DSX_TIMEOUT")
            with mock.patch.object(BUDGET.GitHub, "metadata", return_value=metadata(1000)), \
                    mock.patch.object(BUDGET.time, "time", return_value=1100):
                self.assertEqual(BUDGET.initialize(env), 0)
            self.assertEqual(output.read_text(), "DSX_RUN_STARTED_AT=1000.000000\nDSX_RUN_DEADLINE=22600.000000\nDSX_RUN_ATTEMPT=2\n")
            self.assertNotIn(env["GH_TOKEN"], output.read_text())

    def test_init_expired_attempt_does_not_export_budget(self):
        with tempfile.TemporaryDirectory() as temporary:
            output = Path(temporary) / "env"
            with mock.patch.object(BUDGET.GitHub, "metadata", return_value=metadata(1000)), \
                    mock.patch.object(BUDGET.time, "time", return_value=5000):
                self.assertEqual(BUDGET.initialize(dict(environment(), GITHUB_ENV=str(output))), 124)
            self.assertFalse(output.exists())

    def test_stale_and_invalid_exported_deadlines_rejected(self):
        self.assertEqual(BUDGET.selected_deadline(dict(environment(1000), DSX_RUN_DEADLINE="8200")), 8200)
        self.assertEqual(BUDGET.selected_deadline(dict(environment(1000), DSX_RUN_DEADLINE="22600")), 22600)
        for change in ({"DSX_RUN_ATTEMPT": "1"}, {"DSX_RUN_DEADLINE": "nan"},
                       {"DSX_RUN_STARTED_AT": "1000", "DSX_RUN_DEADLINE": "22601"},
                       {"DSX_RUN_DEADLINE": "999999999999999"}):
            with self.subTest(change=change), self.assertRaises(ValueError):
                BUDGET.selected_deadline(dict(environment(), **change))

    def test_github_attempt_endpoint_and_auth_are_not_shared_with_output(self):
        reply = io.BytesIO(json.dumps(metadata(1000)).encode())
        with mock.patch.object(BUDGET.urllib.request, "urlopen", return_value=reply) as opened:
            self.assertEqual(BUDGET.GitHub(environment()).metadata()["run_attempt"], 2)
        request = opened.call_args.args[0]
        self.assertEqual(request.full_url, "https://api.github.com/repos/NVIDIA/dante/actions/runs/123/attempts/2")
        self.assertEqual(request.get_header("Authorization"), "Bearer not-a-real-token")
        self.assertEqual(opened.call_args.kwargs["timeout"], 5)

    def test_api_transient_failure_retries_and_permanent_auth_failure_does_not(self):
        for status, expected_calls in ((503, 3), (403, 1)):
            with self.subTest(status=status):
                failure = BUDGET.urllib.error.HTTPError("https://api.github.com", status, "secret response body", {}, None)
                with mock.patch.object(BUDGET.urllib.request, "urlopen", side_effect=failure) as opened, \
                        mock.patch.object(BUDGET.time, "sleep") as sleep, self.assertRaisesRegex(ValueError, f"HTTP {status}") as error:
                    BUDGET.GitHub(environment()).metadata()
                self.assertEqual(opened.call_count, expected_calls)
                self.assertEqual(sleep.call_args_list, [mock.call(1), mock.call(2)] if status == 503 else [])
                self.assertNotIn("secret response", str(error.exception))

    def test_complete_requires_all_expected_jobs_including_matrix_and_finalizer(self):
        jobs = [{"name": name, "status": "completed"} for name in BUDGET.EXPECTED_JOBS]
        jobs.append({"name": "deadline", "status": "in_progress"})
        self.assertTrue(BUDGET.work_complete(jobs))
        self.assertFalse(BUDGET.work_complete([job for job in jobs if job["name"] != "bundle"]))
        self.assertFalse(BUDGET.work_complete([dict(job, status="queued") if job["name"] == "images" else job for job in jobs]))

    def test_watcher_exits_after_other_jobs_finish_without_waiting_out_budget(self):
        api = mock.Mock(run=123, attempt=2)
        api.metadata.return_value = metadata(time.time())
        api.earlier_successes.return_value = []
        api.jobs.return_value = [{"name": name, "status": "completed", "conclusion": "success"} for name in BUDGET.EXPECTED_JOBS]
        with mock.patch.object(BUDGET, "GitHub", return_value=api), \
                mock.patch.object(BUDGET.time, "sleep") as sleep:
            self.assertEqual(BUDGET.watch(environment()), 0)
        api.cancel.assert_not_called()
        sleep.assert_not_called()

    def test_partial_bundle_skips_optional_jobs_and_unexpanded_matrix(self):
        for matrix_name in ("vmctl", "vmctl-", "vmctl-${{ matrix.architecture }}"):
            with self.subTest(matrix=matrix_name):
                jobs = [{"name": name, "status": "completed", "conclusion": "success"}
                        for name in ("prepare", "images", "images-amd64", "charts", "bundle")]
                jobs += [{"name": name, "status": "completed", "conclusion": "skipped"}
                         for name in ("native-amd64", "vm-images-arm64", "vm-images-amd64", matrix_name)]
                self.assertTrue(BUDGET.work_complete(jobs))
                api = mock.Mock(run=123, attempt=2)
                api.metadata.return_value = metadata(time.time())
                api.earlier_successes.return_value = []
                api.jobs.return_value = jobs
                with mock.patch.object(BUDGET, "GitHub", return_value=api):
                    self.assertEqual(BUDGET.watch(environment()), 0)
                api.cancel.assert_not_called()

    def test_skipped_finalizer_is_failure_and_unfinished_matrix_is_not_complete(self):
        jobs = [{"name": name, "status": "completed", "conclusion": "skipped"}
                for name in BUDGET.EXPECTED_JOBS]
        api = mock.Mock(run=123, attempt=2)
        api.metadata.return_value = metadata(time.time())
        api.earlier_successes.return_value = []
        api.jobs.return_value = jobs
        with mock.patch.object(BUDGET, "GitHub", return_value=api):
            self.assertEqual(BUDGET.watch(environment()), 1)
        partial = [job for job in jobs if not job["name"].startswith("vmctl-")]
        self.assertFalse(BUDGET.work_complete(partial + [{"name": "vmctl", "status": "queued"}]))

    def test_both_image_matrix_entries_are_required_and_monitored(self):
        jobs = [{"name": {"images": "images-arm64", "native-amd64": "nico-prerequisites-amd64"}.get(name, name),
                 "status": "completed", "conclusion": "success"} for name in BUDGET.EXPECTED_JOBS]
        self.assertTrue(BUDGET.work_complete(jobs))
        self.assertFalse(BUDGET.work_complete([job for job in jobs if job["name"] != "images-amd64"]))
        for status in ("queued", "in_progress"):
            with self.subTest(status=status):
                pending = {"name": "images-amd64", "status": status, "conclusion": ""}
                self.assertFalse(BUDGET.work_complete([*jobs, pending]))
                skipped = [dict(job, conclusion="skipped") if job["name"] == "bundle" else job for job in jobs]
                self.assertFalse(BUDGET.work_complete([*skipped, pending]))
        self.assertTrue(BUDGET.work_complete([*jobs, {"name": "images-amd64", "status": "completed", "conclusion": "success"}]))

    def test_skipped_image_matrix_does_not_require_an_amd64_entry(self):
        jobs = [{"name": name, "status": "completed", "conclusion": "success"}
                for name in BUDGET.EXPECTED_JOBS - {"images", "images-amd64"}]
        for name in ("images", "images-", "images-${{ matrix.architecture }}"):
            with self.subTest(name=name):
                self.assertTrue(BUDGET.work_complete([*jobs, {"name": name, "status": "completed", "conclusion": "skipped"}]))
                self.assertFalse(BUDGET.work_complete([*jobs, {"name": name, "status": "queued", "conclusion": ""}]))

    def test_failed_amd64_image_entry_fails_monitor(self):
        api = mock.Mock(run=123, attempt=2)
        api.metadata.return_value = metadata(time.time())
        api.earlier_successes.return_value = []
        api.jobs.return_value = [{"name": name, "status": "completed", "conclusion": "success"}
                                for name in BUDGET.EXPECTED_JOBS]
        api.jobs.return_value.append({"name": "images-amd64", "status": "completed", "conclusion": "failure"})
        with mock.patch.object(BUDGET, "GitHub", return_value=api):
            self.assertEqual(BUDGET.watch(environment()), 1)
        api.cancel.assert_not_called()

    def test_image_matrix_rerun_preserves_success_and_replaces_active_entry(self):
        earlier = [{"name": {"images": "images-arm64", "native-amd64": "nico-prerequisites-amd64"}.get(name, name),
                    "status": "completed", "conclusion": "success"} for name in BUDGET.EXPECTED_JOBS]
        earlier.append({"name": "images-amd64", "status": "completed", "conclusion": "success"})
        current = [{"name": "bundle", "status": "completed", "conclusion": "skipped"},
                   {"name": "images-amd64", "status": "in_progress", "conclusion": ""}]
        self.assertFalse(BUDGET.work_complete(current, earlier))
        self.assertTrue(BUDGET.work_complete([dict(job, status="completed", conclusion="success") for job in current], earlier))

    def test_prior_lookup_finds_missing_matrix_success_from_older_attempt(self):
        api = BUDGET.GitHub(dict(environment(), GITHUB_RUN_ATTEMPT="3"))
        recent = [{"name": name, "status": "completed", "conclusion": "success"} for name in BUDGET.EXPECTED_JOBS - {"images-amd64"}]
        older = {"name": "images-amd64", "status": "completed", "conclusion": "success"}
        with mock.patch.object(api, "jobs", side_effect=[recent, [older]]) as jobs:
            self.assertIn(older, api.earlier_successes())
        self.assertEqual(jobs.call_args_list, [mock.call(2), mock.call(1)])

    def test_partial_rerun_retains_prior_intentional_skips(self):
        earlier = [{"name": name, "status": "completed", "conclusion": "success" if name == "prepare" else "skipped"}
                   for name in BUDGET.EXPECTED_JOBS - {"images", "bundle"}]
        current = [{"name": name, "status": "completed", "conclusion": "success"} for name in ("images", "bundle")]
        self.assertTrue(BUDGET.work_complete(current, earlier))

    def test_watcher_cancels_then_forces_only_unfinished_run(self):
        env = environment()
        api = mock.Mock(run=123, attempt=2)
        api.metadata.return_value = metadata(1000)
        api.earlier_successes.return_value = []
        api.jobs.return_value = [{"name": "images", "status": "in_progress"}]
        clock = [4550]
        with mock.patch.object(BUDGET, "GitHub", return_value=api), \
                mock.patch.object(BUDGET.time, "time", side_effect=lambda: clock[0]), \
                mock.patch.object(BUDGET.time, "sleep", side_effect=lambda seconds: clock.__setitem__(0, clock[0] + seconds)):
            self.assertEqual(BUDGET.watch(env), 124)
        self.assertEqual(api.cancel.call_args_list, [mock.call(), mock.call(force=True)])

    def test_delayed_monitor_keeps_attempt_deadline_with_default_six_hour_budget(self):
        env = environment()
        env.pop("DSX_TIMEOUT")
        api = mock.Mock(run=123, attempt=2)
        api.metadata.return_value = metadata(1000)
        api.earlier_successes.return_value = []
        api.jobs.return_value = [{"name": "images-arm64", "status": "in_progress"}]
        # An hour spent queuing/setup must not become an extra hour of builds.
        clock = [4600]
        cancellations = []
        api.cancel.side_effect = lambda **kwargs: cancellations.append((clock[0], kwargs.get("force", False)))
        with mock.patch.object(BUDGET, "GitHub", return_value=api), \
                mock.patch.object(BUDGET.time, "time", side_effect=lambda: clock[0]), \
                mock.patch.object(BUDGET.time, "sleep", side_effect=lambda seconds: clock.__setitem__(0, clock[0] + seconds)):
            self.assertEqual(BUDGET.watch(env, poll_seconds=1800), 124)
        self.assertEqual(cancellations, [(22570, False), (22590, True)])
        self.assertLess(clock[0] - 4600, 360 * 60)

    def test_monitor_failure_requests_cancellation_instead_of_leaving_jobs_running(self):
        api = mock.Mock(run=123, attempt=2)
        api.metadata.return_value = metadata(time.time())
        api.earlier_successes.return_value = []
        api.jobs.side_effect = ValueError("API unavailable after retries")
        with mock.patch.object(BUDGET, "GitHub", return_value=api), self.assertRaisesRegex(ValueError, "cancellation requested"):
            BUDGET.watch(environment())
        api.cancel.assert_called_once_with()

    def test_completed_work_is_not_cancelled_at_deadline_boundary(self):
        api = mock.Mock(run=123, attempt=2)
        api.metadata.return_value = metadata(1000)
        api.earlier_successes.return_value = []
        api.jobs.return_value = [{"name": name, "status": "completed", "conclusion": "success"} for name in BUDGET.EXPECTED_JOBS]
        env = environment()
        with mock.patch.object(BUDGET, "GitHub", return_value=api), mock.patch.object(BUDGET.time, "time", return_value=4590):
            self.assertEqual(BUDGET.watch(env), 0)
        api.cancel.assert_not_called()

    def test_failed_publication_also_fails_monitor_so_failed_job_rerun_includes_it(self):
        api = mock.Mock(run=123, attempt=2)
        api.metadata.return_value = metadata(time.time())
        api.earlier_successes.return_value = []
        api.jobs.return_value = [{"name": name, "status": "completed", "conclusion": "success" if name != "images" else "failure"}
                                for name in BUDGET.EXPECTED_JOBS]
        with mock.patch.object(BUDGET, "GitHub", return_value=api):
            self.assertEqual(BUDGET.watch(environment()), 1)
        api.cancel.assert_not_called()

    def test_rerun_reuses_only_prior_successes_and_waits_for_current_finalizer(self):
        previous = [{"name": name, "status": "completed", "conclusion": "success"} for name in BUDGET.EXPECTED_JOBS]
        current = [{"name": name, "status": "completed", "conclusion": "success"} for name in ("images", "bundle")]
        self.assertTrue(BUDGET.work_complete(current, previous))
        self.assertFalse(BUDGET.work_complete(current[:1], previous))
        self.assertFalse(BUDGET.work_complete([dict(job, status="in_progress") for job in current], previous))
        previous = [dict(job, conclusion="failure") if job["name"] == "vmctl-amd64" else job for job in previous]
        self.assertFalse(BUDGET.work_complete(current, previous))

    def test_prior_job_lookup_does_not_resurrect_older_success_after_newer_failure(self):
        api = BUDGET.GitHub(dict(environment(), GITHUB_RUN_ATTEMPT="3"))
        with mock.patch.object(api, "jobs", side_effect=[
                [{"name": "images", "status": "completed", "conclusion": "failure"}],
                [{"name": "images", "status": "completed", "conclusion": "success"},
                 {"name": "charts", "status": "completed", "conclusion": "success"}]]) as jobs:
            self.assertEqual(api.earlier_successes(), [{"name": "charts", "status": "completed", "conclusion": "success"}])
        self.assertEqual(jobs.call_args_list, [mock.call(2), mock.call(1)])

    def command(self, source, seconds=5, grace=0.15, heartbeat=0.1, extra_env=None):
        script = "\n".join([
            "import importlib.util, os, sys, time",
            "spec=importlib.util.spec_from_file_location('budget', sys.argv[1])",
            "budget=importlib.util.module_from_spec(spec); spec.loader.exec_module(budget)",
            "sys.exit(budget.run_command([sys.executable, '-c', sys.argv[2]], 'test-stage', "
            f"time.time()+{seconds}, reserve=0, grace={grace}, heartbeat={heartbeat}))",
        ])
        return subprocess.Popen([sys.executable, "-c", script, str(ROOT / "run-budget.py"), source],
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

    def test_sequential_stages_share_one_deadline(self):
        source = "\n".join([
            "import importlib.util, sys, time",
            "spec=importlib.util.spec_from_file_location('budget', sys.argv[1])",
            "budget=importlib.util.module_from_spec(spec); spec.loader.exec_module(budget)",
            "deadline=time.time()+0.8",
            "assert budget.run_command([sys.executable,'-c','import time; time.sleep(0.2)'], 'first', deadline, reserve=0, grace=0.05) == 0",
            "sys.exit(budget.run_command([sys.executable,'-c','import time; time.sleep(60)'], 'second', deadline, reserve=0, grace=0.05))",
        ])
        started = time.monotonic()
        result = subprocess.run([sys.executable, "-c", source, str(ROOT / "run-budget.py")], text=True,
                                capture_output=True, timeout=5, check=False)
        self.assertEqual(result.returncode, 124, result.stdout + result.stderr)
        self.assertIn("first: finished", result.stdout)
        self.assertIn("second: deadline reached", result.stderr)
        self.assertLess(time.monotonic() - started, 3)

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

    def test_expired_budget_never_starts_child(self):
        with tempfile.TemporaryDirectory() as temporary:
            marker = Path(temporary) / "started"
            result = BUDGET.run_command([sys.executable, "-c", "from pathlib import Path; Path(__import__('sys').argv[1]).touch()", str(marker)],
                                        "expired", time.time() - 1, reserve=0)
            self.assertEqual(result, 124)
            self.assertFalse(marker.exists())

    def test_real_timeout_kills_signal_ignoring_descendant_and_heartbeats(self):
        with tempfile.TemporaryDirectory() as temporary:
            pidfile = Path(temporary) / "pid"
            descendant = "import os,signal,time; from pathlib import Path; signal.signal(signal.SIGTERM,signal.SIG_IGN); Path(os.environ['PIDFILE']).write_text(str(os.getpid())); time.sleep(60)"
            source = "import subprocess,sys,time; subprocess.Popen([sys.executable,'-c'," + repr(descendant) + "]); time.sleep(60)"
            child = self.command(source, seconds=0.8, extra_env={"PIDFILE": str(pidfile)})
            out, err = child.communicate(timeout=5)
            self.assertEqual(child.returncode, 124, out + err)
            self.assertIn("running", out)
            self.assertIn("terminating stage and descendants", err)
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
