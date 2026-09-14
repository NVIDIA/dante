#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

import yaml

from generate_workspace import WORKFLOW_FILES, generate_workspace, parse_args


class DPFWorkspaceTest(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory()
        self.addCleanup(self.temporary.cleanup)
        self.output = Path(self.temporary.name) / "workspace"
        self.options = dict(
            repo_root=Path(__file__).resolve().parents[5], output=self.output,
            workspace_name="nico-dpf-test", target_host="nico-test.invalid",
            remote_user="tester", visualizer_port=9888, openapi_port=9091,
            kubernetes_proxy_port=19001, force=False,
            repository="https://example.invalid/infra-controller.git", revision="a" * 40,
        )
        self.remote = patch("generate_workspace.subprocess.run", side_effect=AssertionError("generation must not invoke Git"))
        self.remote.start()
        self.addCleanup(self.remote.stop)

    def generate(self, **options):
        generate_workspace(**(self.options | options))
        return {name: yaml.safe_load((self.output / name).read_text()) for name in WORKFLOW_FILES}

    def test_dpf_generates_complete_lifecycle_for_both_architectures(self):
        for architecture, target in (("arm64", "images-arm64"), ("amd64", "images-all")):
            with self.subTest(architecture=architecture):
                configs = self.generate(dpf=True, dpf_host_arch=architecture,
                                        dpf_vm_binary_path="/opt/current vmctl/bin/vm", force=True)
                self.assertEqual(sorted(p.name for p in self.output.glob("*.yaml")), sorted(WORKFLOW_FILES))
                for name, config in configs.items():
                    self.assertEqual(config["global"]["block_on_exit"], "always")
                    self.assertTrue(config["global"]["visualizer"]["enabled"])
                    self.assertEqual(config["global"]["visualizer"]["port"], 9888)
                    self.assertEqual(config["ssh"]["ip_address"], "nico-test.invalid")
                    self.assertEqual(len(config["workflows"]), 1)
                    sequence = next(iter(config["workflows"].values()))
                    tasks = config["tasks"]
                    self.assertEqual(set(tasks), set(sequence))
                    self.assertNotIn("destroy-nico-microk8s", tasks)
                    self.assertNotIn("destroy-nico-registry", tasks)
                    self.assertNotIn("uninstall-nico-vm-prereqs", tasks)
                    self.assertNotIn("nico-add-machine-a-tron-instance", tasks)
                    for task, settings in tasks.items():
                        if task.startswith("destroy-nico-"):
                            self.assertEqual(settings["run_when"], "always")
                        if "dpf" in settings:
                            self.assertTrue(settings["dpf"]["enabled"])
                    if "deploy-nico-vms" in tasks:
                        self.assertEqual(sequence[0], "checkout-nico-source")
                        self.assertEqual(tasks["checkout-nico-source"]["revision"], "a" * 40)
                        self.assertEqual(tasks["build-nico-images"]["tag"], "a" * 40)
                        self.assertEqual(tasks["build-nico-images"]["target"], target)
                        self.assertEqual(tasks["install-nico-vm-prereqs"]["remote_vm_binary_path"], "/opt/current vmctl/bin/vm")
                        self.assertFalse(tasks["deploy-nico-microk8s"]["install_if_missing"])
                        self.assertEqual(tasks["deploy-nico-vms"]["force_inject"], 0)
                        self.assertEqual(tasks["deploy-nico-vms"]["machines"], 3)
                        self.assertTrue(tasks["exercise-nico-machine-flow"]["register_only"])
                        self.assertNotIn("NICO_SKIP_DPF", tasks["deploy-nico-prerequisites"]["environment"])
                        self.assertEqual(tasks["prepare-nico-dpf"]["dpf"]["registry"], "nico-test.invalid:5000/nico")
                        self.assertEqual(tasks["prepare-nico-dpf"]["working_directory"], "/home/tester/nico/vm")
                        for before, after in (("prepare-nico-dpf", "deploy-nico-prerequisites"),
                                              ("deploy-nico-prerequisites", "deploy-nico-core"),
                                              ("exercise-nico-machine-flow", "provision-nico-dpf")):
                            self.assertLess(sequence.index(before), sequence.index(after))
                    if "destroy-nico-vms" in tasks:
                        self.assertLess(sequence.index("destroy-nico-prerequisites"), sequence.index("destroy-nico-vms"))
                        self.assertEqual(sequence[-1], "analyze-nico-run")
                        self.assertFalse(tasks["destroy-nico-vms"]["remove_vm_dir"])

    def test_default_and_explicit_opt_out_preserve_normal_workflows(self):
        self.generate()
        original = {name: (self.output / name).read_bytes() for name in WORKFLOW_FILES}
        configs = self.generate(dpf=False, force=True)
        self.assertEqual(original, {name: (self.output / name).read_bytes() for name in WORKFLOW_FILES})
        tasks = configs[WORKFLOW_FILES[0]]["tasks"]
        self.assertEqual(tasks["deploy-nico-vms"]["force_inject"], 1)
        self.assertEqual(tasks["deploy-nico-prerequisites"]["environment"]["NICO_SKIP_DPF"], "true")
        self.assertNotIn("prepare-nico-dpf", tasks)

    def test_rejects_incompatible_options_before_writing(self):
        for options in (
            {"dpf": True}, {"dpf_vm_binary_path": "/opt/vm"}, {"dpf_host_arch": "amd64"},
            {"dpf": True, "dpf_vm_binary_path": "relative/vm"},
            *({"dpf": True, "dpf_vm_binary_path": "/opt/vm", **extra} for extra in (
                {"machines": 4}, {"force_inject": 1}, {"no_vm_lifecycle": True}, {"dpf_host_arch": "riscv64"},
            )),
        ):
            with self.subTest(options=options), self.assertRaises(ValueError):
                self.generate(**options)
            self.assertFalse(self.output.exists())

    def test_dpf_readme_key_mounts_and_refresh_preserve_runtime_files(self):
        key = Path(self.temporary.name) / "fixture key"
        key.write_text("test fixture, not a private key")
        self.generate(dpf=True, dpf_vm_binary_path="/opt/vm", ssh_key_path=key)
        readme = (self.output / "README.md").read_text()
        self.assertIn("13 VMs", readme)
        self.assertIn("--dpf-host-arch arm64", readme)
        self.assertIn("--dpf-vm-binary-path /opt/vm", readme)
        self.assertIn("at least 300 GB", readme)
        self.assertIn("install_if_missing: false", readme)
        self.assertNotIn("Do not preinstall MicroK8s", readme)
        self.assertNotIn("<!-- NICO_HOST_BOOTSTRAP -->", readme)
        self.assertEqual(readme.count('source="$SSH_KEY_PATH",target="$SSH_KEY_PATH",readonly'), 3)
        self.assertEqual(readme.count("127.0.0.1:9888:9888"), 3)
        self.assertIn("--resume-report <run-id> --resume-from prepare-nico-dpf", readme)
        (self.output / ".env").write_text("SSH_USER=preserve\nSSH_PASSWORD=\n")
        (self.output / "reports" / "keep.txt").write_text("previous run")
        self.generate(force=True)
        self.assertEqual((self.output / ".env").read_text(), "SSH_USER=preserve\nSSH_PASSWORD=\n")
        self.assertEqual((self.output / "reports" / "keep.txt").read_text(), "previous run")

    def test_cli_default_and_dpf_opt_out(self):
        for flags, expected, injection in (([], False, 1), (["--dpf"], True, 0), (["--no-dpf"], False, 1)):
            with patch("sys.argv", ["generator", "--workspace-name", "fixture", *flags]):
                args = parse_args()
                self.assertEqual(args.dpf, expected)
                self.assertEqual(args.force_inject, injection)


if __name__ == "__main__":
    unittest.main()
