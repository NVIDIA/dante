# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
import argparse
import tempfile
import unittest
import shutil
import subprocess
import sys
from pathlib import Path

import yaml

from stratumsim.workspace import FORBIDDEN, WORKFLOW_FILES, generate_stratumsim_workspace, validate


class StratumSIMWorkspaceTests(unittest.TestCase):
    def test_legacy_generator_runs_without_plugin_installed(self):
        # Copy the standalone legacy entrypoint, not this optional package.
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            scripts = root / "src/skills/dsx/generate-nico-microk8s-workspace/scripts"
            scripts.mkdir(parents=True)
            entrypoint = scripts / "generate_workspace.py"
            shutil.copy2(Path(__file__).resolve().parents[1] / "generate_workspace.py", entrypoint)
            result = subprocess.run([sys.executable, str(entrypoint), "--help"],
                                    capture_output=True, text=True, check=True)
            self.assertIn("--no-vm-lifecycle", result.stdout)
            self.assertNotIn("--stratumsim-only", result.stdout)
            output = root / "workspace"
            subprocess.run([sys.executable, str(entrypoint), "--dante-repo",
                            str(Path(__file__).resolve().parents[6]), "--output", str(output),
                            "--workspace-name", "legacy-without-plugin", "--target-host", "nico.invalid",
                            "--remote-user", "lab", "--revision", "a"*40, "--git-sha", "a"*40],
                           capture_output=True, text=True, check=True)
            self.assertTrue((output / "dante-deploy-nico-microk8s.yaml").is_file())
            self.assertIn("deploy-nico-vms", (output / "dante-deploy-nico-microk8s.yaml").read_text())

    def test_cli_dispatches_single_host_and_dataset_modes(self):
        scripts = Path(__file__).resolve().parents[1]
        repo = Path(__file__).resolve().parents[6]
        with tempfile.TemporaryDirectory() as directory:
            for mode in ("single", "dataset"):
                output = Path(directory) / mode
                command = [sys.executable, str(scripts / "generate_workspace.py"),
                           "--dante-repo", str(repo), "--output", str(output),
                           "--workspace-name", "plugin-test", "--target-host", "nico.invalid",
                           "--remote-user", "lab", "--repository", "https://example.invalid/nico.git",
                           "--revision", "a"*40, "--git-sha", "a"*40, "--stratumsim-only",
                           "--chart-repository", "oci://registry.example.com/stratum-charts"]
                if mode == "dataset":
                    command += ["--stratumsim-dataset-file", "datasets/brickyard.yaml",
                                "--stratumsim-dataset-racks", "*",
                                "--stratumsim-dataset-performance-profile", "stress"]
                subprocess.run(command, capture_output=True, text=True, check=True)
                deploy = (output / WORKFLOW_FILES[0]).read_text()
                self.assertIn("deploy-nico-stratum-sim", deploy)
                for name in WORKFLOW_FILES:
                    self.assertEqual(yaml.safe_load((output / name).read_text())["ssh"]["user"], "lab")
                    self.assertEqual(yaml.safe_load((output / name).read_text())["global"]["chart_registry"]["repository"],
                                     "oci://registry.example.com/stratum-charts")
                self.assertEqual("dataset_file:" in deploy, mode == "dataset")
                self.assertEqual("dataset_performance_profile: stress" in deploy, mode == "dataset")
                self.assertEqual("nico-api.resources.limits.cpu: 8" in deploy, mode == "dataset")
                self.assertEqual("nico-api.terminationGracePeriodSeconds: 30" in deploy, mode == "dataset")
                self.assertEqual("envConfig.TEMPORAL_INVENTORY_SCHEDULE: '@every 30s'" in deploy, mode == "dataset")
                config = yaml.safe_load(deploy)['tasks']['integrate-nico-stratum-sim']
                tasks = yaml.safe_load(deploy)['tasks']
                deploy_stages = tasks['deploy-nico']
                self.assertEqual(deploy_stages['prepare-nico-lab-config'].get('stratumsim_dataset_performance_profile'),
                                 'stress' if mode == 'dataset' else None)
                if mode == 'dataset':
                    self.assertEqual(deploy_stages['deploy-nico-site-agent']['values']['resources.requests.cpu'], '500m')
                    self.assertEqual(deploy_stages['deploy-nico-site-agent']['values']['resources.limits.cpu'], 2)
                    self.assertEqual(deploy_stages['deploy-nico-core']['values']['nico-api.resources.limits.cpu'], 8)
                self.assertEqual(config['max_retries'], 1 if mode == 'dataset' else 5)
                self.assertEqual(config['discovery_timeout_seconds'], 1200)

    def test_stress_requires_dataset(self):
        entrypoint = Path(__file__).resolve().parents[1] / "generate_workspace.py"
        result = subprocess.run([sys.executable, str(entrypoint), "--stratumsim-only",
                                 "--stratumsim-dataset-performance-profile", "stress"],
                                capture_output=True, text=True)
        self.assertNotEqual(result.returncode, 0)

    def test_cli_rejects_dpf_options_in_stratumsim_workflow(self):
        entrypoint = Path(__file__).resolve().parents[1] / "generate_workspace.py"
        for flags in (["--dpf"], ["--dpf-host-arch", "arm64"]):
            result = subprocess.run(
                [sys.executable, str(entrypoint), "--workspace-name", "invalid-mixed",
                 "--stratumsim-only", *flags], capture_output=True, text=True)
            self.assertEqual(result.returncode, 2)
            self.assertIn("StratumSIM-only workflows do not support DPF", result.stderr)

    def test_all_racks_is_explicit_and_does_not_change_single_host_default(self):
        with tempfile.TemporaryDirectory() as directory:
            args = self.args(Path(directory))
            args.stratumsim_dataset_file = "datasets/brickyard.yaml"
            args.stratumsim_dataset_racks = ["*"]
            generate_stratumsim_workspace(args)
            text = (args.output / WORKFLOW_FILES[0]).read_text()
            self.assertIn('dataset_racks: ["*"]', text)
            config = yaml.safe_load(text)
            tasks = config["tasks"]
            namespace = tasks["deploy-nico-stratum-sim"]["namespace"]
            self.assertTrue(namespace.startswith("stratumsim-dataset-"))
            self.assertEqual(tasks["integrate-nico-stratum-sim"]["stratumsim_namespace"], namespace)
            deploy_stages = tasks["deploy-nico"]
            # NICo stage validation precedes creation of the simulator. Its
            # dataset readiness belongs to integrate-nico-stratum-sim instead.
            self.assertNotIn(namespace, deploy_stages["diagnose-nico"]["namespaces"])
            validation_namespaces = [entry["name"] for entry in deploy_stages["validate-nico"]["namespaces"]]
            self.assertNotIn(namespace, validation_namespaces)
            self.assertNotIn("stratumsim", validation_namespaces)
            self.assertEqual(config["workflows"]["deploy-nico-stratumsim"],
                             ["deploy-nico", "deploy-nico-stratum-sim", "integrate-nico-stratum-sim"])
            destroy = yaml.safe_load((args.output / WORKFLOW_FILES[1]).read_text())["tasks"]
            self.assertEqual(destroy["destroy-nico-stratum-sim"]["namespace"], namespace)
            self.assertIn("expected_machine_count: 1", text)  # generic validator minimum; dataset has exact gates
            self.assertIn("--stratumsim-dataset-racks '*'", (args.output / "README.md").read_text())
            args.force = True
            args.stratumsim_dataset_racks = ["*", "rack-a"]
            with self.assertRaisesRegex(ValueError, "rack selection"):
                generate_stratumsim_workspace(args)

    def args(self, output):
        return argparse.Namespace(output=output, dante_repo=Path(__file__).resolve().parents[6],
                                  workspace_name="stratum-lab", target_host="spark.example", remote_user="lab",
                                  repository="https://example.invalid/nico.git", revision="a"*40, git_sha="a"*40,
                                  visualizer_port=8899, openapi_port=8092, kubernetes_proxy_port=18002,
                                  stratumsim_proxy_port=18090, ssh_key_path=None, force=False,
                                  no_vm_lifecycle=False, minimum_disk_gb=50)

    def test_separate_files_and_components(self):
        with tempfile.TemporaryDirectory() as directory:
            output=Path(directory)
            generate_stratumsim_workspace(self.args(output))
            self.assertEqual(sorted(p.name for p in output.glob("*.yaml")), sorted(WFLOW for WFLOW in WORKFLOW_FILES))
            for name in WORKFLOW_FILES:
                text=(output/name).read_text()
                for task in FORBIDDEN:
                    self.assertNotIn(task,text)
                self.assertIn("port: 8899",text)
                self.assertIn("local_port: 18090",text)
                self.assertIn("remote_forward_port: 18090",text)
                self.assertIn("/home/lab/",text)
                self.assertIn("source_path: /home/lab/nico/infra-controller\n",text)
                self.assertNotIn("infra-controller-fork",text)
                self.assertNotIn("REPLACE_WITH_",text)
            self.assertEqual((output/".env").stat().st_mode & 0o777,0o600)
            self.assertIn("127.0.0.1:8899:8899",(output/"README.md").read_text())
            self.assertFalse((output/"patches").exists())
            self.assertNotIn("allow_empty_site_topology", (output/WORKFLOW_FILES[0]).read_text())

    def test_refuses_mixed_family_even_with_force(self):
        with tempfile.TemporaryDirectory() as directory:
            output=Path(directory)
            legacy=output/"dante-deploy-nico-microk8s.yaml"
            legacy.write_text("existing")
            args=self.args(output); args.force=True
            with self.assertRaisesRegex(ValueError,"mixed"):
                generate_stratumsim_workspace(args)
            self.assertEqual(legacy.read_text(),"existing")
            self.assertFalse((output/"README.md").exists())

    def test_refresh_preserves_credentials_reports_and_requires_force(self):
        with tempfile.TemporaryDirectory() as directory:
            output=Path(directory); args=self.args(output)
            generate_stratumsim_workspace(args)
            (output/".env").write_text("sentinel")
            (output/"reports"/"sentinel").write_text("report")
            with self.assertRaises(FileExistsError):
                generate_stratumsim_workspace(args)
            args.force=True;generate_stratumsim_workspace(args)
            self.assertEqual((output/".env").read_text(),"sentinel")
            self.assertEqual((output/"reports"/"sentinel").read_text(),"report")

    def test_foreign_tasks_rejected(self):
        for task in FORBIDDEN:
            with self.assertRaisesRegex(ValueError,"excluded"):
                validate("    - "+task,True)

    def test_explicit_simulator_image(self):
        with tempfile.TemporaryDirectory() as directory:
            args = self.args(Path(directory))
            args.stratumsim_image = "spark.example:5000/dante/stratumsim:source-v1"
            args.stratumsim_source_revision = "b" * 40
            generate_stratumsim_workspace(args)
            text = (args.output / WORKFLOW_FILES[0]).read_text()
            self.assertIn("    image: " + args.stratumsim_image, text)
            self.assertNotIn("redfish_proxy_image:", text)
            self.assertNotIn("nico-runtime-container:", text)
            selected = yaml.safe_load(text)['tasks']['deploy-nico-stratum-sim']
            self.assertEqual(selected['build']['revision'], "b" * 40)
            self.assertEqual(selected['image_registry']['images']['stratumsim'], {'repository': 'spark.example:5000/dante', 'path': 'stratumsim', 'tag': 'source-v1'})

    def test_simulator_source_and_cache_tags_remain_aligned(self):
        for revision in (None, "c" * 40):
            with self.subTest(revision=revision), tempfile.TemporaryDirectory() as directory:
                args = self.args(Path(directory))
                args.stratumsim_source_revision = revision
                generate_stratumsim_workspace(args)
                selected = yaml.safe_load((args.output / WORKFLOW_FILES[0]).read_text())['tasks']['deploy-nico-stratum-sim']
                source_revision = revision or "7e3296a19ec584055b52c52e4f5ea60454ee4361"
                self.assertEqual(selected['build']['revision'], source_revision)
                self.assertEqual(selected['image_registry']['images']['stratumsim']['tag'], source_revision[:12])
                self.assertTrue(selected['image'].endswith(":" + source_revision[:12]))

    def test_invalid_simulator_image_leaves_output_absent(self):
        for image in ("stratumsim", "registry:5000/stratumsim", "stratumsim:latest", "stratumsim:v1\nother: true", "registry.example/stratumsim@sha256:" + "b" * 64):
            with self.subTest(image=image), tempfile.TemporaryDirectory() as directory:
                args = self.args(Path(directory) / "workspace")
                args.stratumsim_image = image
                args.stratumsim_source_revision = "b" * 40
                with self.assertRaisesRegex(ValueError, "image requires"):
                    generate_stratumsim_workspace(args)
                self.assertFalse(args.output.exists())

    def test_dataset_is_opt_in_and_uses_separate_namespace(self):
        with tempfile.TemporaryDirectory() as directory:
            args = self.args(Path(directory))
            args.stratumsim_dataset_file = "datasets/operator equipment.yaml"
            generate_stratumsim_workspace(args)
            deploy = (args.output / WORKFLOW_FILES[0]).read_text()
            destroy = (args.output / WORKFLOW_FILES[1]).read_text()
            self.assertIn('dataset_file: "datasets/operator equipment.yaml"', deploy)
            self.assertIn("namespace: stratumsim-dataset-", deploy)
            self.assertIn("namespace: stratumsim-dataset-", destroy)
            self.assertNotIn("    namespace: stratumsim\n", deploy)
            self.assertFalse((args.output / "datasets").exists())
            self.assertIn("does not copy or publish", (args.output / "README.md").read_text())

    def test_dataset_rejects_traversal_before_generation(self):
        for name in ("../secret.yaml", "/tmp/data.yaml", "data.json", "data.yaml\nother: true"):
            with self.subTest(name=name), tempfile.TemporaryDirectory() as directory:
                args = self.args(Path(directory) / "workspace")
                args.stratumsim_dataset_file = name
                with self.assertRaisesRegex(ValueError, "workspace-relative YAML"):
                    generate_stratumsim_workspace(args)
                self.assertFalse(args.output.exists())


if __name__ == "__main__":
    unittest.main()
