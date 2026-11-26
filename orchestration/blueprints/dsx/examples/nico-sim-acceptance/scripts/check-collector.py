# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Check collection against saved real artifacts and deliberately damaged copies.

This does not contact a cluster or run NICo tests. Supply a completed passing
result directory containing taskrun.json, pod.json and the three pytest files.
"""
import argparse
from contextlib import redirect_stdout
from copy import deepcopy
import importlib.util
import io
import json
from pathlib import Path
from tempfile import TemporaryDirectory
from types import SimpleNamespace
from unittest.mock import patch
import urllib.parse
import xml.etree.ElementTree as ET

parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument("--recorded-results", type=Path, required=True)
parser.add_argument("--report", type=Path, required=True)
args = parser.parse_args()
spec = importlib.util.spec_from_file_location("collector", Path(__file__).with_name("collect-results.py"))
collector = importlib.util.module_from_spec(spec)
spec.loader.exec_module(collector)
files = ["junit-test-report.xml", "requested-test-cases.json", "pytest-exit-code.txt"]
baseline = {"task": json.loads((args.recorded_results / "taskrun.json").read_text()),
            "pod": json.loads((args.recorded_results / "pod.json").read_text()),
            "files": {name: (args.recorded_results / name).read_bytes() for name in files}}
expected = json.loads(baseline["files"]["requested-test-cases.json"])
checks = []


def check(label, mutate=lambda data: None, *, passes=False, malformed=False):
    data = deepcopy(baseline)
    mutate(data)
    with TemporaryDirectory(prefix="nico-collector-check-") as temporary:
        root = Path(temporary)
        manifest, output = root / "selected.txt", root / "results"
        manifest.write_text("\n".join(expected) + "\n")
        argv = ["collect-results.py", "--testwave-url", "https://unused.example.invalid", "--cluster", "unused",
                "--namespace", "unused", "--run", "recorded", "--manifest", str(manifest),
                "--output", str(output), "--kubectl", "kubectl --context=unused"]

        def download(url, **kwargs):
            name = urllib.parse.parse_qs(urllib.parse.urlsplit(url).query)["path"][0]
            return io.BytesIO(data["files"][name])

        pod = SimpleNamespace(returncode=0 if data["pod"] is not None else 1, stdout=json.dumps(data["pod"]))
        with patch.object(collector.subprocess, "check_output", return_value=json.dumps(data["task"])), \
                patch.object(collector.subprocess, "run", return_value=pod), \
                patch.object(collector.urllib.request, "urlopen", side_effect=download), \
                patch("sys.argv", argv), redirect_stdout(io.StringIO()):
            try:
                collector.main()
                raise AssertionError("Collector did not return an exit status")
            except ET.ParseError:
                assert malformed, label
                assert not (output / "verification.json").exists(), label
                summary = None
            except SystemExit as result:
                assert not malformed and result.code == (0 if passes else 1), label
                summary = json.loads((output / "verification.json").read_text())
                assert summary["gate_passed"] is passes, label
                assert summary["pytest_exit_code"] == int(data["files"]["pytest-exit-code.txt"]), label
        # Execution failures must not prevent preservation of actual pytest artifacts.
        assert all((output / name).read_bytes() == data["files"][name] for name in files), label
        checks.append({"check": label, "passed": True, "gate_passed": summary["gate_passed"] if summary else None,
                       "artifact_bytes_preserved": True})


def junit_change(data, operation):
    root = ET.fromstring(data["files"]["junit-test-report.xml"])
    operation(root)
    data["files"]["junit-test-report.xml"] = ET.tostring(root)


check("recorded successful run", passes=True)
check("TaskRun failed despite passing pytest", lambda d: d["task"]["status"]["conditions"][0].update(status="False"))
check("TaskRun condition unknown", lambda d: d["task"]["status"]["conditions"][0].update(status="Unknown"))
check("TaskRun condition missing", lambda d: d["task"]["status"].update(conditions=[]))
check("TaskRun completion missing", lambda d: d["task"]["status"].pop("completionTime"))
check("TaskRun step failed", lambda d: d["task"]["status"]["steps"][0]["terminated"].update(exitCode=9))
check("TaskRun step nonterminated", lambda d: d["task"]["status"]["steps"][0].pop("terminated"))
check("TaskRun step omitted", lambda d: d["task"]["status"]["steps"].pop())
check("TaskRun exit code malformed", lambda d: d["task"]["status"]["steps"][0]["terminated"].update(exitCode="0"))
check("Pod step failed despite successful TaskRun", lambda d: d["pod"]["status"]["containerStatuses"][0]["state"]["terminated"].update(exitCode=7))
check("Pod step running", lambda d: d["pod"]["status"]["containerStatuses"][0].update(state={"running": {}}))
check("Pod step omitted", lambda d: d["pod"]["status"]["containerStatuses"].pop())
check("Pod unavailable", lambda d: d.update(pod=None))
check("Malformed TaskRun step list", lambda d: d["task"]["status"].update(steps=None))
check("Duplicate JUnit testcase", lambda d: junit_change(d, lambda root: root.append(deepcopy(next(root.iter("testcase"))))))
check("JUnit teardown error", lambda d: junit_change(d, lambda root: ET.SubElement(next(root.iter("testcase")), "error", message="fixture teardown failed")))
check("Actual pytest nonzero", lambda d: d["files"].update({"pytest-exit-code.txt": b"1\n"}))
check("Malformed JUnit preserved without a passing gate", lambda d: d["files"].update({"junit-test-report.xml": b"<broken"}), malformed=True)
report = {"scope": "Offline collector checks using saved real results and mutated copies; no NICo tests or cluster calls",
          "baseline_requested_cases": len(expected), "checks_passed": len(checks), "checks": checks}
args.report.write_text(json.dumps(report, indent=2) + "\n")
print(json.dumps({"recorded_cases": len(expected), "collector_checks_passed": len(checks), "live_tests_run": False}))
