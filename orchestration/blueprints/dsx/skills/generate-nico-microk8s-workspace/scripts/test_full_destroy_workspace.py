# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Check full teardown ordering, scope and rejection before output writes."""
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

import yaml

REPO = Path(__file__).resolve().parents[5]
SCRIPT = Path(__file__).resolve().parents[2] / "generate-dsx-workspace/scripts/generate_workspace.py"


class FullDestroyWorkspaceTests(unittest.TestCase):
    def generate(self, output, *extra, profile="--full-destroy"):
        return subprocess.run([sys.executable, str(SCRIPT), "--dante-repo", str(REPO),
                               "--output", str(output), "--workspace-name", "existing-lab",
                               "--target-host", "spark-test", "--remote-user", "operator",
                               profile, "--full-destroy-root", "/home/operator/nico/existing-lab",
                               "--cleanup-builder-name", "dante-existing-lab", *extra],
                              text=True, capture_output=True)

    def test_graph_cleanup_and_deterministic_refresh(self):
        with tempfile.TemporaryDirectory() as tmp:
            output = Path(tmp) / "workspace"
            result = self.generate(output)
            self.assertEqual(result.returncode, 0, result.stderr)
            file = output / "destroy-dsx-full.yaml"
            before = file.read_bytes()
            config = yaml.safe_load(before)
            steps = config["workflows"]["destroy-dsx-full"]
            self.assertEqual([step["name"] if isinstance(step, dict) else step for step in steps],
                             ["destroy-nico", "destroy-stratum-sim", "destroy-rms", "destroy-nico", "destroy-nico"])
            self.assertEqual(steps[0]["config"]["phase"], "applications")
            self.assertEqual(steps[-1]["config"]["phase"], "infrastructure")
            self.assertTrue(steps[-2]["config"]["destroy-nico-lab"]["skip"])
            self.assertEqual(set(config["tasks"]), {"destroy-nico", "destroy-rms", "destroy-stratum-sim"})
            nico = config["tasks"]["destroy-nico"]
            self.assertTrue(nico["dpf_lifecycle"]["enabled"])
            self.assertTrue(nico["vm_lifecycle"])
            self.assertFalse(nico["best_effort"])
            self.assertEqual(nico["run_when"], "healthy")
            self.assertTrue(nico["destroy-nico-vms"]["dpf"]["enabled"])
            self.assertTrue(nico["uninstall-nico-vm-prereqs"]["remove_vm_dir"])
            self.assertTrue(nico["destroy-nico-registry"]["remove_data_volume"])
            self.assertTrue(nico["destroy-nico-microk8s"]["remove_snap"])
            self.assertTrue(nico["destroy-nico-microk8s"]["reset"])
            lab = nico["destroy-nico-lab"]
            self.assertTrue(all(lab[k] for k in ("remove_source", "remove_images", "remove_build_cache")))
            self.assertEqual(lab["source_path"], "/home/operator/nico/existing-lab/infra-controller")
            self.assertEqual(lab["image_repository_prefix"], "spark-test:5000/nico")
            self.assertEqual(lab["build_cache_builder"], "dante-existing-lab")
            self.assertFalse(config["tasks"]["destroy-rms"]["clients_detached"])
            self.assertEqual(config["global"]["block_on_exit"], "always")
            self.assertTrue(config["global"]["visualizer"]["enabled"])
            self.assertEqual(config["global"]["visualizer"]["host"], "0.0.0.0")
            self.assertEqual(list(output.glob("*.yaml")), [file])
            self.assertEqual(self.generate(output, "--force").returncode, 0)
            self.assertEqual(file.read_bytes(), before)

    def test_dsx_alias_and_scoped_second_builder(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            original, alias = root / "original", root / "alias"
            for output, profile in ((original, "--full-destroy"), (alias, "--full-dsx-destroy")):
                result = self.generate(output, "--cleanup-dpf-builder-name", "dante-dpf-existing-lab", profile=profile)
                self.assertEqual(result.returncode, 0, result.stderr)
            name = "destroy-dsx-full.yaml"
            self.assertEqual((original / name).read_bytes(), (alias / name).read_bytes())
            config = yaml.safe_load((alias / name).read_text())
            cleanup = config["workflows"]["destroy-dsx-full"][-2]["config"]
            self.assertFalse(cleanup["vm_lifecycle"])
            self.assertTrue(cleanup["destroy-nico-prerequisites"]["skip"])
            self.assertTrue(cleanup["destroy-nico-microk8s"]["skip"])
            self.assertTrue(cleanup["destroy-nico-registry"]["skip"])
            lab = cleanup["destroy-nico-lab"]
            self.assertFalse(lab["skip"])
            self.assertEqual(lab["build_cache_builder"], "dante-dpf-existing-lab")
            self.assertEqual(lab["source_path"], "")
            self.assertEqual(lab["lab_source_path"], "")
            self.assertEqual(lab["build_cache_filter"], "")
            self.assertFalse(lab["remove_source"])
            self.assertFalse(lab["remove_images"])

    def test_rejects_unsafe_roots_and_shared_builder_without_output(self):
        for extra in (("--full-destroy-root", "/home/operator/nico"),
                      ("--full-destroy-root", "/home/operator/nico/../other"),
                      ("--full-destroy-root", "/home/other/nico/lab"),
                      ("--cleanup-builder-name", "default"),
                      ("--cleanup-dpf-builder-name", "default"), ("--dpf",)):
            with self.subTest(extra=extra), tempfile.TemporaryDirectory() as tmp:
                output = Path(tmp) / "workspace"
                self.assertNotEqual(self.generate(output, *extra).returncode, 0)
                self.assertFalse(output.exists())

    def test_rejects_mixed_workflows(self):
        with tempfile.TemporaryDirectory() as tmp:
            output = Path(tmp)
            deploy = output / "deploy.yaml"
            deploy.write_text("workflows: {deploy: [deploy-nico]}\n")
            self.assertNotEqual(self.generate(output, "--force").returncode, 0)
            self.assertEqual(list(output.iterdir()), [deploy])
