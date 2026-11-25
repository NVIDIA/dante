# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Check warm retention, DSX public names and gated separate redeployment plans."""
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

import yaml

REPO = Path(__file__).parents[5]
SCRIPT = Path(__file__).resolve().parents[2] / "generate-dsx-workspace/scripts/generate_workspace.py"


class DSXRedeployTests(unittest.TestCase):
    def test_dsx_entrypoint_excludes_standalone_stratumsim(self):
        result = subprocess.run([sys.executable, str(SCRIPT), "--help"], capture_output=True, text=True)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("--full-dsx-deploy", result.stdout)
        self.assertNotIn("--stratumsim-only", result.stdout)
        # Unsupported flags must fail before a workspace can be written.
        with tempfile.TemporaryDirectory() as tmp:
            output = Path(tmp) / "workspace"
            result = subprocess.run([sys.executable, str(SCRIPT), "--workspace-name", "dsx-lab",
                                     "--output", str(output), "--stratumsim-only"], capture_output=True, text=True)
            self.assertEqual(result.returncode, 2)
            self.assertIn("unrecognized arguments: --stratumsim-only", result.stderr)
            self.assertFalse(output.exists())

    def inputs(self, root):
        values = {"nico_repository": "https://example.com/nico.git", "nico_revision": "a" * 40,
                  "stratum_repository": "https://example.com/stratum.git", "stratum_revision": "b" * 40,
                  "rms_repository": "https://example.com/rms.git", "rms_revision": "c" * 40,
                  "bazel_path": "/opt/bazel", "control_plane_ip": "192.0.2.10", "target_node_name": "remote-node"}
        (root / "inputs.json").write_text(json.dumps(values))
        (root / "equipment.yaml").write_text("racks: []\n")

    def command(self, root, output, *extra):
        return [sys.executable, str(SCRIPT), "--dante-repo", str(REPO), "--output", str(output),
                "--workspace-name", "existing-lab", "--target-host", "remote-node.example",
                "--remote-user", "operator", "--full-destroy-root", "/home/operator/nico/existing-lab", *extra]

    def test_warm_alias_and_retention_without_builder_names(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            results = []
            for index, flag in enumerate(("--warm-destroy", "--warm-dsx-destroy")):
                output = root / str(index)
                result = subprocess.run(self.command(root, output, flag), capture_output=True, text=True)
                self.assertEqual(result.returncode, 0, result.stderr)
                files = list(output.glob("*.yaml"))
                self.assertEqual([p.name for p in files], ["destroy-dsx-warm.yaml"])
                results.append(files[0].read_bytes())
                config = yaml.safe_load(results[-1])
                steps = config["workflows"]["destroy-dsx-warm"]
                self.assertEqual([s["name"] if isinstance(s, dict) else s for s in steps],
                                 ["destroy-nico", "destroy-stratum-sim", "destroy-rms", "destroy-nico"])
                task = config["tasks"]["destroy-nico"]
                for stage in ("destroy-nico-lab", "destroy-nico-microk8s", "destroy-nico-registry", "uninstall-nico-vm-prereqs"):
                    self.assertTrue(task[stage]["skip"])
                for field in ("remove_source", "remove_images", "remove_build_cache"):
                    self.assertFalse(task["destroy-nico-lab"][field])
                self.assertFalse(task["destroy-nico-microk8s"]["reset"])
                self.assertFalse(task["destroy-nico-microk8s"]["remove_snap"])
                self.assertFalse(task["destroy-nico-registry"]["remove_data_volume"])
                self.assertFalse(task["uninstall-nico-vm-prereqs"]["remove_vm_dir"])
                self.assertTrue(task["vm_lifecycle"])
                self.assertTrue(task["dpf_lifecycle"]["enabled"])
                self.assertNotIn("nico-microk8s", (output / "README.md").read_text())
            self.assertEqual(results[0], results[1])

    def test_both_redeploy_modes_are_separate_and_gated(self):
        for mode, count in (("warm", 4), ("full", 5)):
            with self.subTest(mode=mode), tempfile.TemporaryDirectory() as tmp:
                root = Path(tmp); self.inputs(root); output = root / "plan"
                args = self.command(root, output, "--dsx-redeploy", mode,
                                    "--full-deploy-inputs", str(root / "inputs.json"),
                                    "--full-deploy-dataset", str(root / "equipment.yaml"),
                                    "--cleanup-builder-name", "dante-nico-existing-lab",
                                    "--cleanup-dpf-builder-name", "dante-dpf-existing-lab")
                result = subprocess.run(args, capture_output=True, text=True)
                self.assertEqual(result.returncode, 0, result.stderr)
                plan = json.loads((output / "dsx-plan.json").read_text())
                first, second = plan["phases"]
                self.assertEqual(first["config"], "destroy-dsx-" + mode + ".yaml")
                self.assertEqual(second["config"], "deploy-dsx-full.yaml")
                self.assertEqual(second["requires_phase"], "destroy")
                self.assertEqual(second["requires_terminal_status"], "completed")
                self.assertTrue(second["requires_resource_checks"])
                for phase, expected in ((first, count), (second, 8)):
                    directory = output / phase["workspace"]
                    self.assertEqual([p.name for p in directory.glob("*.yaml")], [phase["config"]])
                    config = yaml.safe_load((directory / phase["config"]).read_text())
                    self.assertEqual(list(config["workflows"]), [phase["workflow"]])
                    self.assertEqual(len(config["workflows"][phase["workflow"]]), expected)
                    self.assertTrue((directory / "reports").is_dir())
                    self.assertNotIn(".dsx-plan-", (directory / "README.md").read_text())
                self.assertEqual(plan["target"]["host"], "remote-node.example")
                self.assertFalse(list(output.glob("*.yaml")))
                # Existing plans/reports must not be replaced by regeneration.
                original = (output / "dsx-plan.json").read_bytes()
                self.assertNotEqual(subprocess.run(args, capture_output=True).returncode, 0)
                self.assertEqual((output / "dsx-plan.json").read_bytes(), original)

    def test_redeploy_failure_does_not_publish_half_plan(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp); self.inputs(root); output = root / "plan"
            result = subprocess.run(self.command(root, output, "--dsx-redeploy", "warm",
                                                "--full-deploy-inputs", str(root / "inputs.json"),
                                                "--full-deploy-dataset", str(root / "missing.yaml")), capture_output=True)
            self.assertNotEqual(result.returncode, 0)
            self.assertFalse(output.exists())

    def test_mixed_profiles_and_mismatched_identity_rejected(self):
        for flags in (("--full-destroy",), ("--warm-destroy",),
                      ("--full-deploy",), ("--force",), ("--workspace-name", "different")):
            with self.subTest(flags=flags), tempfile.TemporaryDirectory() as tmp:
                root = Path(tmp); self.inputs(root); output = root / "plan"
                result = subprocess.run(self.command(root, output, "--dsx-redeploy", "warm",
                                                    "--full-deploy-inputs", str(root / "inputs.json"),
                                                    "--full-deploy-dataset", str(root / "equipment.yaml"), *flags), capture_output=True)
                self.assertNotEqual(result.returncode, 0)
                self.assertFalse(output.exists())
