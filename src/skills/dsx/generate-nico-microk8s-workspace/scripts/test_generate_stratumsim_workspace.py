# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
import argparse
import tempfile
import unittest
from pathlib import Path

from generate_stratumsim_workspace import FORBIDDEN, WORKFLOW_FILES, generate_stratumsim_workspace, validate


class StratumSIMWorkspaceTests(unittest.TestCase):
    def test_all_racks_is_explicit_and_does_not_change_single_host_default(self):
        with tempfile.TemporaryDirectory() as directory:
            args = self.args(Path(directory))
            args.stratumsim_dataset_file = "datasets/brickyard.yaml"
            args.stratumsim_dataset_racks = ["*"]
            generate_stratumsim_workspace(args)
            text = (args.output / WORKFLOW_FILES[0]).read_text()
            self.assertIn('dataset_racks: ["*"]', text)
            self.assertIn("expected_machine_count: 1", text)  # generic validator minimum; dataset has exact gates
            self.assertIn("--stratumsim-dataset-racks '*'", (args.output / "README.md").read_text())
            args.force = True
            args.stratumsim_dataset_racks = ["*", "rack-a"]
            with self.assertRaisesRegex(ValueError, "rack selection"):
                generate_stratumsim_workspace(args)

    def args(self, output):
        return argparse.Namespace(output=output, dante_repo=Path(__file__).resolve().parents[5],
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
            args.stratumsim_image = "spark.example:5000/dante/stratumsim@sha256:" + "b" * 64
            generate_stratumsim_workspace(args)
            text = (args.output / WORKFLOW_FILES[0]).read_text()
            self.assertIn("    image: " + args.stratumsim_image, text)
            self.assertNotIn("redfish_proxy_image:", text)
            self.assertNotIn("nico-runtime-container:", text)

    def test_invalid_simulator_image_leaves_output_absent(self):
        for image in ("stratumsim", "registry:5000/stratumsim", "stratumsim:latest", "stratumsim:v1\nother: true"):
            with self.subTest(image=image), tempfile.TemporaryDirectory() as directory:
                args = self.args(Path(directory) / "workspace")
                args.stratumsim_image = image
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
