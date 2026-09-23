# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Collect actual pytest artifacts and reject missing, duplicate or nonpassing cases."""
import argparse
from collections import Counter
import json
from pathlib import Path
import shlex
import subprocess
import urllib.parse
import urllib.request
import xml.etree.ElementTree as ET


def identity(nodeid):
    parts = nodeid.split("::")
    return (".".join([parts[0].removesuffix(".py").replace("/", "."), *parts[1:-1]]), parts[-1])


def step_evidence(entries, expected_names, *, pod=False):
    """Require complete, unique termination evidence for every declared step."""
    records = []
    if not isinstance(entries, list):
        entries = []
    for entry in entries:
        entry = entry if isinstance(entry, dict) else {}
        state = entry.get("state") if pod else entry
        state = state if isinstance(state, dict) else {}
        terminated = state.get("terminated")
        terminated = terminated if isinstance(terminated, dict) else {}
        exit_code = terminated.get("exitCode")
        records.append({"name": entry.get("name"), "exit_code": exit_code,
                        "terminated": bool(terminated),
                        "passed": (bool(terminated) and type(exit_code) is int and exit_code == 0
                                   and "running" not in state and "waiting" not in state)})
    valid_names = (isinstance(expected_names, list) and bool(expected_names)
                   and all(isinstance(name, str) and name for name in expected_names)
                   and len(expected_names) == len(set(expected_names)))
    matched = (valid_names and all(isinstance(row["name"], str) for row in records)
               and Counter(row["name"] for row in records) == Counter(expected_names))
    return records, bool(matched and all(row["passed"] for row in records))


def execution_evidence(task, pod):
    status = task.get("status", {})
    status = status if isinstance(status, dict) else {}
    conditions = status.get("conditions")
    conditions = conditions if isinstance(conditions, list) else []
    succeeded = [c for c in conditions if isinstance(c, dict) and c.get("type") == "Succeeded"]
    task_succeeded = len(succeeded) == 1 and succeeded[0].get("status") == "True"
    spec = status.get("taskSpec") or task.get("spec", {}).get("taskSpec") or {}
    declared = spec.get("steps", []) if isinstance(spec, dict) else []
    names = [step.get("name") if isinstance(step, dict) else None for step in declared] if isinstance(declared, list) else []
    task_steps, task_steps_ok = step_evidence(status.get("steps"), names)
    pod = pod if isinstance(pod, dict) else {}
    pod_status, pod_spec = pod.get("status") or {}, pod.get("spec") or {}
    pod_status = pod_status if isinstance(pod_status, dict) else {}
    pod_spec = pod_spec if isinstance(pod_spec, dict) else {}
    containers = pod_spec.get("containers", [])
    pod_names = [c.get("name") if isinstance(c, dict) else None for c in containers] if isinstance(containers, list) else []
    pod_steps, pod_steps_ok = step_evidence(pod_status.get("containerStatuses"), pod_names, pod=True)
    return {"taskrun_completion_time": status.get("completionTime"),
            "taskrun_conditions": [{key: c.get(key) for key in ("type", "status", "reason")} for c in conditions if isinstance(c, dict)],
            "taskrun_succeeded": task_succeeded, "task_steps": task_steps, "task_steps_verified": task_steps_ok,
            "pod_phase": pod_status.get("phase"), "pod_steps": pod_steps, "pod_steps_verified": pod_steps_ok,
            "execution_succeeded": bool(status.get("completionTime") and task_succeeded and task_steps_ok
                                        and pod_status.get("phase") == "Succeeded" and pod_steps_ok)}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--testwave-url", required=True)
    parser.add_argument("--cluster", required=True)
    parser.add_argument("--namespace", required=True)
    parser.add_argument("--run", required=True)
    parser.add_argument("--manifest", type=Path, required=True)
    parser.add_argument("--output", type=Path, required=True)
    parser.add_argument("--kubectl", required=True, help="Explicit command, for example 'microk8s kubectl' or 'kubectl --context=qa'")
    args = parser.parse_args()
    out = args.output
    out.mkdir(parents=True, exist_ok=False)
    k = shlex.split(args.kubectl)
    task = json.loads(subprocess.check_output(k + ["get", "taskrun", args.run, "-n", args.namespace, "-o", "json"]))
    (out / "taskrun.json").write_text(json.dumps(task, indent=2) + "\n")
    task_status = task.get("status") or {}
    pod_name = task_status.get("podName") if isinstance(task_status, dict) else None
    pod = None
    if pod_name:
        response = subprocess.run(k + ["get", "pod", pod_name, "-n", args.namespace, "-o", "json"], capture_output=True, text=True)
        if response.returncode == 0:
            (out / "pod.json").write_text(response.stdout)
            pod = json.loads(response.stdout)
    for filename in ["junit-test-report.xml", "requested-test-cases.json", "pytest-exit-code.txt"]:
        query = urllib.parse.urlencode({"cluster": args.cluster, "namespace": args.namespace,
                                       "taskRunName": args.run, "path": filename})
        with urllib.request.urlopen(args.testwave_url.rstrip("/") + "/artifacts/download?" + query, timeout=30) as response:
            (out / filename).write_bytes(response.read())
    requested = json.loads((out / "requested-test-cases.json").read_text())
    expected = args.manifest.read_text().splitlines()
    assert expected and len(expected) == len(set(expected)), "Invalid expected manifest"
    cases = []
    for case in ET.parse(out / "junit-test-report.xml").iter("testcase"):
        status, detail = "passed", ""
        for tag in ["failure", "error", "skipped"]:
            element = case.find(tag)
            if element is not None:
                status, detail = tag, element.get("message", "") + "\n" + (element.text or "")
                break
        cases.append({"class": case.get("classname"), "name": case.get("name"), "status": status,
                      "seconds": case.get("time"), "detail": detail})
    want = Counter(identity(case) for case in expected)
    actual = Counter((case["class"], case["name"]) for case in cases)
    counts = {status: sum(case["status"] == status for case in cases) for status in ["passed", "failure", "error", "skipped"]}
    exit_code = int((out / "pytest-exit-code.txt").read_text())
    summary = {"run": args.run, "counts": counts, "total": len(cases), "requested_total": len(requested),
               "requested_matches_manifest": Counter(requested) == Counter(expected), "pytest_exit_code": exit_code,
               "missing": list((want - actual).elements()), "unexpected_or_duplicate": list((actual - want).elements())}
    summary.update(execution_evidence(task, pod))
    summary["gate_passed"] = (summary["execution_succeeded"] and exit_code == 0 and summary["requested_matches_manifest"] and not summary["missing"]
                              and not summary["unexpected_or_duplicate"] and counts["passed"] == len(expected))
    (out / "cases.json").write_text(json.dumps(cases, indent=2) + "\n")
    (out / "verification.json").write_text(json.dumps(summary, indent=2) + "\n")
    print(json.dumps(summary, indent=2))
    raise SystemExit(0 if summary["gate_passed"] else 1)


if __name__ == "__main__":
    main()
