# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
import copy
import json
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import patch

import microk8s_calico as calico


def daemonset(method="first-found"):
    return {"apiVersion": "apps/v1", "kind": "DaemonSet", "metadata": {"name": "calico-node", "namespace": "kube-system"},
            "spec": {"template": {"spec": {"containers": [{"name": "calico-node", "image": "unchanged",
                "env": [{"name": "IP", "value": "autodetect"}, {"name": "IP_AUTODETECTION_METHOD", "value": method},
                        {"name": "UNRELATED", "value": "preserve"}]}]}}}}


class CalicoSetupTests(unittest.TestCase):
    def setUp(self):
        self.directory = tempfile.TemporaryDirectory()
        self.addCleanup(self.directory.cleanup)
        self.manifest = Path(self.directory.name) / "cni.yaml"
        self.live = daemonset()
        self.saved = {"apiVersion": "v1", "kind": "List", "items": [
            {"kind": "ConfigMap", "metadata": {"name": "unrelated"}, "data": {"keep": "unchanged"}}, copy.deepcopy(self.live)]}
        self.manifest.write_text("# Preserve the MicroK8s YAML layout\n  - name: IP\n    value: autodetect\n  - name: IP_AUTODETECTION_METHOD\n    value: first-found\n# unrelated content\n")
        self.original = self.manifest.read_bytes()
        self.nodes = {"items": [{"metadata": {"name": "spark-test"}, "status": {
            "addresses": [{"type": "InternalIP", "address": "192.0.2.10"}]}}]}
        self.commands = []
        self.assigned = "192.0.2.10"
        self.actual = "192.0.2.10/24"
        self.fail_rollout = False
        self.annotation_pending_reads = 0

    def run_command(self, command, **kwargs):
        self.commands.append(command)
        if command[0] == "ip":
            return json.dumps([{"addr_info": [{"local": self.assigned}]}])
        args = command[3:]
        if args[:2] == ["get", "nodes"]:
            nodes = copy.deepcopy(self.nodes)
            if self.annotation_pending_reads > 0:
                self.annotation_pending_reads -= 1
            else:
                nodes["items"][0]["metadata"]["annotations"] = {"projectcalico.org/IPv4Address": self.actual}
            return json.dumps(nodes)
        if args[0] == "create":
            self.assertIn("--dry-run=client", args)
            text = self.manifest.read_text()
            if text.startswith("{"):
                return text
            saved = calico.reconcile_manifest(self.saved) if calico.METHOD in text else self.saved
            return json.dumps(saved)
        if args[:2] == ["get", "daemonset"]:
            return json.dumps(self.live)
        if args[0] == "patch":
            changes = json.loads(args[-1])
            calico.calico_container(self.live)["env"] = changes["spec"]["template"]["spec"]["containers"][0]["env"]
            return "patched"
        if args[0] == "rollout" and self.fail_rollout:
            raise subprocess.CalledProcessError(1, command)
        if args[0] in ("rollout", "wait"):
            return "ready"
        raise AssertionError(command)

    def configure(self):
        with patch.object(calico.subprocess, "check_output", side_effect=self.run_command):
            calico.configure("/snap/bin/microk8s", 1, self.manifest)

    def test_reconcile_persists_backup_preserves_resources_and_is_idempotent(self):
        self.configure()
        updated = calico.reconcile_manifest(self.saved)
        self.assertEqual(updated["items"][0], self.saved["items"][0])
        self.assertEqual(updated["items"][1], calico.reconcile(self.saved["items"][1]))
        self.assertEqual(self.manifest.read_bytes(), self.original.replace(b'first-found', b'"kubernetes-internal-ip"'))
        backups = list(self.manifest.parent.glob("cni.yaml.dante-backup-*"))
        self.assertEqual(len(backups), 1)
        self.assertEqual(backups[0].read_bytes(), self.original)
        self.assertEqual(backups[0].stat().st_mode & 0o777, 0o600)
        timestamp = self.manifest.stat().st_mtime_ns
        self.commands.clear()
        self.configure()
        self.assertEqual(self.manifest.stat().st_mtime_ns, timestamp)
        self.assertFalse(any("patch" in command for command in self.commands))
        self.assertTrue(any("rollout" in command for command in self.commands))

    def test_invalid_host_identity_rejected_before_mutations(self):
        for case in ("multiple-nodes", "missing-ip", "link-local", "unassigned"):
            with self.subTest(case=case):
                original_nodes = copy.deepcopy(self.nodes)
                if case == "multiple-nodes":
                    self.nodes["items"].append(copy.deepcopy(self.nodes["items"][0]))
                elif case == "missing-ip":
                    self.nodes["items"][0]["status"]["addresses"] = []
                elif case == "link-local":
                    self.nodes["items"][0]["status"]["addresses"][0]["address"] = "169.254.1.1"
                else:
                    self.assigned = "192.0.2.11"
                with self.assertRaises(RuntimeError):
                    self.configure()
                self.assertEqual(self.manifest.read_bytes(), self.original)
                self.assertFalse(any("patch" in command for command in self.commands))
                self.nodes = original_nodes

    def test_unknown_manifest_and_ambiguous_environment_fail_before_mutation(self):
        for target in ("saved", "live"):
            with self.subTest(target=target):
                if target == "saved":
                    self.manifest.write_text('{"kind":"List","items":[]}')
                else:
                    self.manifest.write_bytes(self.original)
                    calico.calico_container(self.live)["env"].append({"name": "IP", "value": "conflict"})
                before = self.manifest.read_bytes()
                with self.assertRaises(RuntimeError):
                    self.configure()
                self.assertEqual(self.manifest.read_bytes(), before)
                self.assertFalse(any("patch" in command for command in self.commands))

    def test_rollout_failure_is_not_reported_as_success(self):
        self.fail_rollout = True
        with self.assertRaises(subprocess.CalledProcessError):
            self.configure()

    def test_wrong_calico_address_fails_convergence(self):
        self.actual = "198.18.0.1/24"
        with patch.object(calico.time, "monotonic", side_effect=[0, 2]):
            with self.assertRaisesRegex(RuntimeError, "did not converge"):
                self.configure()

    def test_delayed_node_annotation_is_retried_without_a_calico_node_crd(self):
        self.annotation_pending_reads = 3
        with patch.object(calico.time, "sleep"):
            self.configure()
        self.assertEqual(self.annotation_pending_reads, 0)
        self.assertFalse(any("nodes.crd.projectcalico.org" in command for command in self.commands))

    def test_missing_node_annotation_fails_convergence(self):
        self.annotation_pending_reads = 10**9
        with patch.object(calico.time, "monotonic", side_effect=[0, 2]):
            with self.assertRaisesRegex(RuntimeError, "did not converge"):
                self.configure()

    def test_node_identity_change_during_rollout_fails(self):
        original_identity = calico.node_identity
        with patch.object(calico, "node_identity", side_effect=[original_identity(self.nodes), ("spark-test", "192.0.2.11")]):
            with self.assertRaisesRegex(RuntimeError, "identity changed"):
                self.configure()

    def test_manifest_json_stream_and_list(self):
        resources = self.saved["items"]
        stream = "\n".join(json.dumps(resource) for resource in resources)
        self.assertEqual(calico.manifest_documents(stream), self.saved)
        self.assertEqual(calico.manifest_documents(json.dumps(self.saved)), self.saved)

    def test_unknown_yaml_layout_is_rejected_before_mutation(self):
        self.manifest.write_text("# missing expected environment stanza\n")
        before = self.manifest.read_bytes()
        with self.assertRaisesRegex(RuntimeError, "layout"):
            self.configure()
        self.assertEqual(self.manifest.read_bytes(), before)
        self.assertFalse(any("patch" in command for command in self.commands))

    def test_symlink_manifest_is_rejected(self):
        alternate = self.manifest.parent / "alternate.yaml"
        alternate.symlink_to(self.manifest)
        with patch.object(calico.subprocess, "check_output", side_effect=self.run_command):
            with self.assertRaisesRegex(RuntimeError, "regular file"):
                calico.configure("/snap/bin/microk8s", 1, alternate)


if __name__ == "__main__":
    unittest.main()
