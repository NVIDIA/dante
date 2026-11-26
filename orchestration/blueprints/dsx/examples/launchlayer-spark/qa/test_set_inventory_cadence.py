# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Exercise migration boundaries without a cluster or external commands."""

import contextlib
import importlib.util
import io
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import time
import unittest
from unittest.mock import patch


spec = importlib.util.spec_from_file_location(
    "inventory_cadence", Path(__file__).with_name("set-inventory-cadence.py")
)
cadence = importlib.util.module_from_spec(spec)
spec.loader.exec_module(cadence)

CLUSTER = "11111111-1111-4111-8111-111111111111"
INVENTORY = {"inventory-site-config-" + CLUSTER, "inventory-vpc-" + CLUSTER}
OTHER = {"provision-tenant-" + CLUSTER, "inventory-vpc-another-site"}


class Cluster:
    def __init__(self, fail_upgrade=False, fail_rollback=False, helm_schedule=None):
        self.schedule = "@every 3m"
        self.replicas = 3
        self.workflows = INVENTORY | OTHER
        self.terminated = []
        self.mutations = []
        self.helm_commands = []
        self.fail_upgrade = fail_upgrade
        self.fail_rollback = fail_rollback
        self.helm_schedule = helm_schedule

    def run(self, command):
        if command[:2] == ["helm", "status"]:
            return json.dumps({"version": 7})
        if command[:3] == ["helm", "get", "values"]:
            return json.dumps({"envConfig": {"TEMPORAL_INVENTORY_SCHEDULE":
                                             self.helm_schedule or self.schedule}})
        if command[:2] == ["helm", "upgrade"]:
            self.helm_commands.append(command)
            self.mutations.append("upgrade")
            self.schedule = command[-1].split("=", 1)[1]
            if self.fail_upgrade:
                raise RuntimeError("injected Helm upgrade failure")
            return ""
        if command[:2] == ["helm", "rollback"]:
            self.helm_commands.append(command)
            self.mutations.append("rollback")
            if self.fail_rollback:
                raise RuntimeError("injected Helm rollback failure")
            self.schedule = "@every 3m"
            return ""
        if command[:2] == ["kubectl", "get"]:
            kind = command[2]
            if kind == "configmap":
                return json.dumps({"data": {"CLUSTER_ID": CLUSTER,
                    "TEMPORAL_SUBSCRIBE_NAMESPACE": CLUSTER,
                    "TEMPORAL_INVENTORY_SCHEDULE": self.schedule}})
            if kind == "statefulset":
                return json.dumps({"metadata": {"uid": "agent-owner"},
                                   "spec": {"replicas": self.replicas}})
            if kind == "deployment":
                env = {"TEMPORAL_CLI_ADDRESS": "temporal:7233",
                       "TEMPORAL_CLI_TLS_CA": "/tls/ca.crt",
                       "TEMPORAL_CLI_TLS_CERT": "/tls/tls.crt",
                       "TEMPORAL_CLI_TLS_KEY": "/tls/tls.key",
                       "TEMPORAL_CLI_TLS_SERVER_NAME": "temporal.test"}
                return json.dumps({"spec": {"template": {"spec": {"containers": [
                    {"env": [{"name": k, "value": v} for k, v in env.items()]}
                ]}}}})
            if kind == "pods":
                return json.dumps({"items": []})
        if command[:2] == ["kubectl", "scale"]:
            self.mutations.append("scale")
            self.replicas = int(command[-1].split("=")[1])
            if self.replicas:
                self.workflows |= INVENTORY
            return ""
        if command[:3] == ["kubectl", "rollout", "status"]:
            return ""
        if "temporal" in command and "workflow" in command:
            action = command[command.index("workflow") + 1]
            if action == "list":
                return json.dumps([{"execution": {"workflowId": wid}}
                                   for wid in sorted(self.workflows)])
            wid = command[command.index("--workflow-id") + 1]
            if action == "show":
                return json.dumps({"events": [{"workflowExecutionStartedEventAttributes":
                                               {"cronSchedule": self.schedule}}]})
            if action == "terminate":
                self.terminated.append(wid)
                self.workflows.remove(wid)
                return ""
        raise AssertionError(f"Unexpected command: {command}")


class MigrationTests(unittest.TestCase):
    def invoke(self, cluster, *options):
        with tempfile.TemporaryDirectory() as tmp:
            Path(tmp, "Chart.yaml").write_text("name: site-agent\n")
            with patch("sys.argv", ["set-inventory-cadence", "--chart", tmp, *options]), \
                    patch.object(cadence, "run", cluster.run), \
                    contextlib.redirect_stdout(io.StringIO()):
                cadence.main()

    def test_endpoint_override_preserves_verified_tls(self):
        class RecordingCluster(Cluster):
            def __init__(self):
                super().__init__()
                self.temporal_commands = []

            def run(self, command):
                if "temporal" in command and "workflow" in command:
                    self.temporal_commands.append(command)
                return super().run(command)

        cluster = RecordingCluster()
        address = "temporal.temporal.svc.cluster.local:7233"
        self.invoke(cluster, "--temporal-address", address)
        self.assertTrue(cluster.temporal_commands)
        for command in cluster.temporal_commands:
            self.assertEqual(command[command.index("--address") + 1], address)
            for flag in ["--tls-ca-path", "--tls-cert-path", "--tls-key-path"]:
                self.assertIn(flag, command)
            self.assertEqual(command[command.index("--tls-server-name") + 1], "temporal.test")
            self.assertNotIn("--tls-disable-host-verification", command)
        self.assertEqual(cluster.mutations, [])

    def test_preview_has_no_mutations(self):
        cluster = Cluster()
        self.invoke(cluster)
        self.assertEqual(cluster.mutations, [])
        self.assertEqual(cluster.terminated, [])

    def test_owner_drift_fails_before_any_mutation(self):
        cluster = Cluster(helm_schedule="@every 15s")
        with self.assertRaisesRegex(RuntimeError, "differs from Helm"):
            self.invoke(cluster, "--apply")
        self.assertEqual(cluster.mutations, [])
        self.assertEqual(cluster.terminated, [])

    def test_apply_replaces_only_this_sites_inventory_and_restores_replicas(self):
        cluster = Cluster()
        self.invoke(cluster, "--apply")
        self.assertEqual(set(cluster.terminated), INVENTORY)
        self.assertTrue(OTHER <= cluster.workflows)
        self.assertEqual(cluster.schedule, "@every 15s")
        self.assertEqual(cluster.replicas, 3)
        self.assertTrue(all("--no-hooks" in command for command in cluster.helm_commands))

    def test_partial_upgrade_failure_restores_old_cadence(self):
        cluster = Cluster(fail_upgrade=True)
        with self.assertRaisesRegex(RuntimeError, "injected Helm"):
            self.invoke(cluster, "--apply")
        self.assertIn("rollback", cluster.mutations)
        self.assertTrue(all("--no-hooks" in command for command in cluster.helm_commands))
        self.assertEqual(cluster.schedule, "@every 3m")
        self.assertEqual(cluster.replicas, 3)
        self.assertTrue(OTHER <= cluster.workflows)

    def test_matching_schedule_is_an_idempotent_noop(self):
        cluster = Cluster()
        self.invoke(cluster, "--apply", "--schedule", "@every 3m")
        self.assertEqual(cluster.mutations, [])
        self.assertEqual(cluster.terminated, [])

    def test_failed_rollback_does_not_leave_agent_scaled_to_zero(self):
        cluster = Cluster(fail_upgrade=True, fail_rollback=True)
        with self.assertRaisesRegex(RuntimeError, "Migration and rollback failed"):
            self.invoke(cluster, "--apply")
        self.assertEqual(cluster.replicas, 3)
        self.assertTrue(OTHER <= cluster.workflows)


class CommandTimeoutTests(unittest.TestCase):
    @unittest.skipUnless(os.name == "posix", "POSIX process-group behavior")
    def test_timeout_prevents_wrapper_child_from_writing_after_rollback(self):
        with tempfile.TemporaryDirectory() as temporary:
            marker = Path(temporary) / "late-write"
            child = "import pathlib,time; time.sleep(1); pathlib.Path(" + repr(str(marker)) + ").write_text('late')"
            wrapper = "import subprocess,sys,time; subprocess.Popen([sys.executable,'-c'," + repr(child) + "]); time.sleep(3)"
            with self.assertRaises(subprocess.TimeoutExpired):
                cadence.run([sys.executable, "-c", wrapper], timeout=0.3)
            time.sleep(1.1)
            self.assertFalse(marker.exists(), "A timed-out wrapper left a live child")


if __name__ == "__main__":
    unittest.main()
