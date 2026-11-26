# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Render a TestWave workflow using site inputs; never apply or start a run."""
import argparse
import json
from pathlib import Path
import re

package = Path(__file__).resolve().parents[1]
parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument("--config", type=Path, required=True)
parser.add_argument("--manifest", type=Path, required=True)
parser.add_argument("--output", type=Path, required=True)
parser.add_argument("--scope", choices=["retained-165", "original-193"], default="retained-165")
args = parser.parse_args()
config = json.loads(args.config.read_text())
assert "REPLACE" not in json.dumps(config), "Fill all installation-specific configuration values"
assert re.fullmatch(r"[^\s]+@sha256:[a-f0-9]{64}", config["image"]), "Use an immutable QA image digest"
taskrun_timeout = config.get("taskrun_timeout")
assert (isinstance(taskrun_timeout, str)
        and re.fullmatch(r"(?:\d+h)?(?:\d+m)?(?:\d+s)?", taskrun_timeout)
        and any(int(value) > 0 for value in re.findall(r"\d+", taskrun_timeout))), \
    "Set taskrun_timeout explicitly to a positive duration such as 2h50m or 90m before launch"
cases = args.manifest.read_text().splitlines()
approved = (package / "manifests" / (args.scope + ".txt")).read_text().splitlines()
assert cases and len(cases) == len(set(cases)) and set(cases) <= set(approved)
environment = dict(config["environment"])
test_timeout = config.get("test_timeout_seconds", 900)
assert type(test_timeout) is int and test_timeout > 0, "test_timeout_seconds must be a positive integer"
assert not any("SECRET" in key or key in {"NICO_TOKEN", "NICOCLI_AUTH_TOKEN"} for key in environment), "Credentials belong in the referenced Secret"
assert environment["NICO_QA_MACHINE_IDS"].startswith("fm1"), "Supply only the dedicated QA host allowlist"
environment.update(PYTHONPATH="/tests", NICO_QA_AUTH_MODE="keycloak", NICO_QA_ROLE_SEPARATION="true",
                   NICO_TEST_NETWORK_MODEL="fnn", NICO_QA_TEST_TIMEOUT_SECONDS=str(test_timeout), CI="true",
                   HOME="/tmp/qa-home", FORGE_ADMIN_CLI_PATH="/opt/carbide/nico-admin-cli",
                   CLIENT_CERT_PATH="/qa-mtls/tls.crt", CLIENT_KEY_PATH="/qa-mtls/tls.key",
                   ROOT_CA_PATH="/qa-mtls/ca.crt")
workflow = {
    "apiVersion": "testwave.nvidia.com/v1", "kind": "TestWorkflow",
    "metadata": {"name": config["name"], "namespace": config["namespace"],
                 "labels": {"suite": "nico-sim-acceptance"},
                 "annotations": {"dante.nvidia.com/acceptance-scope": args.scope}},
    "spec": {"targetCluster": config["cluster"], "trigger": {"type": "manual"},
             "taskRunSpec": {"serviceAccountName": config["service_account"], "timeout": taskrun_timeout},
             "taskSpec": {"volumes": [{"name": "qa-mtls", "secret": {"secretName": config["mtls_secret"], "defaultMode": 256}}],
                          "steps": [{"name": config["name"], "image": config["image"], "imagePullPolicy": "IfNotPresent",
                                     "workingDir": "/tests", "command": ["uv", "run", "python", "run-acceptance.py"], "args": cases,
                                     "envFrom": [{"secretRef": {"name": config["credentials_secret"]}}],
                                     "env": [{"name": k, "value": v} for k, v in environment.items()],
                                     "volumeMounts": [{"name": "qa-mtls", "mountPath": "/qa-mtls", "readOnly": True}],
                                     "computeResources": {"requests": {"cpu": "500m", "memory": "1Gi"},
                                                          "limits": {"cpu": "4", "memory": "6Gi"}},
                                     "onError": "continue"}]}}}
assert all(isinstance(v, str) for v in environment.values())
args.output.write_text(json.dumps(workflow, indent=2) + "\n")
print(json.dumps({"workflow": str(args.output), "scope": args.scope,
                  "requested_cases": len(cases), "test_timeout_seconds": test_timeout, "launched": False}))
