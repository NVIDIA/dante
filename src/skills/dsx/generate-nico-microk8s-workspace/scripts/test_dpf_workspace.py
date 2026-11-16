#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

import yaml

from generate_workspace import DPF_TEMPLATE, WORKFLOW_FILES, generate_workspace, parse_args

REPO_ROOT = Path(__file__).resolve().parents[5]


class DPFWorkspaceTest(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory()
        self.addCleanup(self.temporary.cleanup)
        self.output = Path(self.temporary.name) / "workspace"
        self.options = dict(
            repo_root=REPO_ROOT, output=self.output,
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

    def test_dpf_selects_the_dpf_lifecycle_for_both_architectures(self):
        expected_tasks = {
            "dante-deploy-nico-microk8s.yaml": ("deploy-nico-microk8s", ["deploy-nico"]),
            "dante-destroy-nico-microk8s.yaml": ("destroy-nico-microk8s", ["destroy-nico"]),
            "dante-nico-microk8s.yaml": ("deploy-and-destroy-nico-microk8s", ["deploy-nico", "destroy-nico"]),
        }
        for architecture, target in (("arm64", "images"), ("amd64", "images-all")):
            with self.subTest(architecture=architecture):
                configs = self.generate(dpf=True, dpf_host_arch=architecture, force=True,
                                        chart_repository="oci://registry.example.com/dpf-charts")
                self.assertEqual(sorted(p.name for p in self.output.glob("*.yaml")), sorted(WORKFLOW_FILES))
                for name, config in configs.items():
                    workflow, tasks = expected_tasks[name]
                    self.assertEqual(config["global"]["block_on_exit"], "always")
                    self.assertEqual(config["global"]["chart_registry"]["repository"], "oci://registry.example.com/dpf-charts")
                    self.assertTrue(config["global"]["visualizer"]["enabled"])
                    self.assertEqual(config["global"]["visualizer"]["port"], 9888)
                    self.assertEqual(config["ssh"]["ip_address"], "nico-test.invalid")
                    self.assertEqual(config["workflows"], {workflow: tasks})
                    self.assertEqual(list(config["tasks"]), tasks)
                    for task, settings in config["tasks"].items():
                        self.assertTrue(settings["dpf_lifecycle"]["enabled"])
                        self.assertTrue(settings["vm_lifecycle"])
                        self.assertNotIn("rms_lifecycle", settings)
                    if "deploy-nico" in config["tasks"]:
                        dn = config["tasks"]["deploy-nico"]
                        self.assertEqual(dn["checkout-nico-source"]["revision"], "a" * 40)
                        self.assertEqual(dn["checkout-nico-source"]["repository"], "https://example.invalid/infra-controller.git")
                        self.assertNotIn("skip", dn["checkout-nico-source"])
                        self.assertEqual(dn["build-nico-images"]["tag"], "a" * 40)
                        self.assertEqual(dn["build-nico-images"]["target"], target)
                        self.assertTrue(dn["deploy-nico-microk8s"]["install_if_missing"])
                        self.assertEqual(dn["deploy-nico-vms"]["machines"], 3)
                        self.assertFalse(dn["exercise-nico-machine-flow"]["register_only"])
                        # NICo's prerequisites install DPF on a fresh host.
                        self.assertNotIn("NICO_SKIP_DPF", dn["deploy-nico-prerequisites"]["environment"])
                        self.assertEqual(dn["prepare-nico-dpf"]["dpf"]["registry"], "nico-test.invalid:5000/nico")
                        self.assertEqual(dn["prepare-nico-dpf"]["working_directory"], "/home/tester/nico/vm")
                        # A fresh host has no VM artifacts: deploy-nico builds them on
                        # the target, with the settings prepare-nico-dpf binds to.
                        images, runtime = dn["build-nico-vm-images"], dn["build-nico-vm-runtime"]
                        prepare = dn["prepare-nico-dpf"]
                        for stage in (images, runtime):
                            self.assertTrue(stage["enabled"])
                            self.assertFalse(stage["local"])
                            self.assertEqual(stage["working_directory"], prepare["working_directory"])
                        self.assertEqual(images["vm_binary_path"], "/home/tester/nico/vm/bin/vm")
                        self.assertEqual(images["source_path"], dn["configure-nico"]["source_path"])
                        for key in ("registry", "image_tag", "chart_version", "scout_binary_path"):
                            self.assertEqual(images[key], prepare["dpf"][key], key)
                        self.assertEqual(images["image_tag"], "a" * 40)
                        self.assertEqual(images["scout_binary_path"], dn["build-nico-images"]["source_path"]
                                         + "/target-arm64-local/aarch64-unknown-linux-gnu/release/forge-scout")
                        for stage in ("build-nico-images", "prepare-nico-lab-config", "prepare-nico-dpf",
                                      "deploy-nico-prerequisites", "deploy-nico-vms", "exercise-nico-machine-flow"):
                            self.assertTrue(dn[stage]["dpf"]["enabled"], stage)
                    if "destroy-nico" in config["tasks"]:
                        dd = config["tasks"]["destroy-nico"]
                        self.assertEqual(dd["run_when"], "always")
                        self.assertFalse(dd["destroy-nico-vms"]["remove_vm_dir"])
                        self.assertTrue(dd["destroy-nico-vms"]["dpf"]["enabled"])
                        for stage in ("destroy-nico-lab", "destroy-nico-microk8s", "destroy-nico-registry", "uninstall-nico-vm-prereqs"):
                            self.assertTrue(dd[stage]["skip"], stage)
                    # Analysis runs once, in whichever orchestrator runs last.
                    analyses = [settings["analyze-nico-run"] for settings in config["tasks"].values()]
                    self.assertEqual([not a.get("skip", False) for a in analyses], [False] * (len(analyses) - 1) + [True])
                    self.assertTrue(analyses[-1]["include_metrics"])

    def test_arm_dpf_pins_use_native_services_and_retain_full_dpf_lifecycle(self):
        # These published source pins lack images-machine-validation-arm.
        # DPF uses modeled firmware and OperationalReady/MachineReady checks,
        # so a cache miss must select the supported native service recipe.
        for revision in (
            "b2a72e643609a8c188d06fb31ee2781c638d6bf8",
            "956544eb66ab86b60df9452d9ec649a711f82304",
        ):
            with self.subTest(revision=revision):
                configs = self.generate(dpf=True, revision=revision, force=True)
                for config in configs.values():
                    if "deploy-nico" not in config["tasks"]:
                        continue
                    task = config["tasks"]["deploy-nico"]
                    self.assertEqual(task["checkout-nico-source"]["revision"], revision)
                    self.assertEqual(task["build-nico-images"]["tag"], revision)
                    self.assertEqual(task["build-nico-images"]["target"], "images")
                    self.assertTrue(task["build-nico-images"]["dpf"]["enabled"])
                    self.assertTrue(task["vm_lifecycle"])
                    self.assertTrue(task["dpf_lifecycle"]["enabled"])
                    self.assertEqual(task["deploy-nico-vms"]["machines"], 3)
                    flow = task["exercise-nico-machine-flow"]
                    self.assertTrue(flow["dpf"]["enabled"])
                    self.assertFalse(flow["register_only"])

    def test_non_dpf_workspace_is_control_plane_only(self):
        # The non-DPF VM lab ran the NVUE DPU shim, which Dante no longer
        # ships: without DPF, only the VM-free control-plane graph remains.
        with self.assertRaisesRegex(ValueError, "non-DPF VM lifecycle was removed"):
            self.generate()
        self.assertFalse(self.output.exists())
        configs = self.generate(dpf=False, no_vm_lifecycle=True)
        dn = configs[WORKFLOW_FILES[0]]["tasks"]["deploy-nico"]
        self.assertFalse(dn["dpf_lifecycle"]["enabled"])
        self.assertFalse(dn["vm_lifecycle"])
        self.assertEqual(dn["build-nico-images"]["target"], "images")
        self.assertEqual(dn["deploy-nico-prerequisites"]["environment"]["NICO_SKIP_DPF"], "true")
        for stage in ("prepare-nico-dpf", "install-nico-vm-prereqs", "deploy-nico-vms", "exercise-nico-machine-flow"):
            self.assertNotIn(stage, dn)

    def test_rejects_incompatible_options_before_writing(self):
        for options in (
            {"dpf_host_arch": "amd64"},
            *({"dpf": True, **extra} for extra in (
                {"machines": 4}, {"no_vm_lifecycle": True}, {"dpf_host_arch": "riscv64"},
            )),
        ):
            with self.subTest(options=options), self.assertRaises(ValueError):
                self.generate(**options)
            self.assertFalse(self.output.exists())

    def test_rejects_dpf_template_without_dpf_lifecycle(self):
        repo = Path(self.temporary.name) / "repo"
        examples = repo / "docs" / "examples" / "dsx"
        examples.mkdir(parents=True)
        source = REPO_ROOT / "docs" / "examples" / "dsx"
        for path in source.iterdir():
            if path.is_file():
                (examples / path.name).write_text(path.read_text())
        dpf = (examples / DPF_TEMPLATE).read_text()
        (examples / DPF_TEMPLATE).write_text(dpf.replace("    dpf_lifecycle:\n      enabled: true\n", "    dpf_lifecycle:\n      enabled: false\n", 1))
        with self.assertRaisesRegex(ValueError, "deploy-nico.dpf_lifecycle.enabled"):
            self.generate(dpf=True, repo_root=repo)
        self.assertFalse(self.output.exists())

    def test_rejects_dpf_template_that_needs_a_preinstalled_cluster(self):
        # The DPF profile must deploy on a fresh host: NICo installs MicroK8s
        # and DPF, so a template that skips either is rejected.
        repo = Path(self.temporary.name) / "repo-fresh-host"
        examples = repo / "docs" / "examples" / "dsx"
        examples.mkdir(parents=True)
        source = REPO_ROOT / "docs" / "examples" / "dsx"
        for path in source.iterdir():
            if path.is_file():
                (examples / path.name).write_text(path.read_text())
        dpf = (examples / DPF_TEMPLATE).read_text()
        for edited, message in (
            (dpf.replace("      install_if_missing: true\n", "      install_if_missing: false\n", 1),
             "install_if_missing: true"),
            (dpf.replace("        NICO_SKIP_RMS: 'true'\n", "        NICO_SKIP_DPF: \"true\"\n        NICO_SKIP_RMS: 'true'\n", 1),
             "NICO_SKIP_DPF must be unset"),
            # prepare-nico-dpf fails on a fresh host unless deploy-nico builds
            # the VM artifacts it binds to.
            (dpf.replace("    build-nico-vm-images:\n      enabled: true\n", "    build-nico-vm-images:\n      enabled: false\n", 1),
             "build-nico-vm-images.enabled: true"),
            (dpf.replace("    build-nico-vm-runtime:\n      enabled: true\n", "    build-nico-vm-runtime:\n      enabled: false\n", 1),
             "build-nico-vm-runtime.enabled: true"),
            (dpf.replace("      image_tag: REPLACE_WITH_INFRA_CONTROLLER_GIT_SHA\n      chart_version: 0.1.0\n",
                         "      image_tag: REPLACE_WITH_INFRA_CONTROLLER_GIT_SHA\n      chart_version: 1.0.0\n", 1),
             "build-nico-vm-images.chart_version: 0.1.0"),
        ):
            with self.subTest(message=message):
                self.assertNotEqual(edited, dpf)
                (examples / DPF_TEMPLATE).write_text(edited)
                with self.assertRaisesRegex(ValueError, message):
                    self.generate(dpf=True, repo_root=repo)
                self.assertFalse(self.output.exists())

    def test_dpf_readme_key_mounts_and_refresh_preserve_runtime_files(self):
        key = Path(self.temporary.name) / "fixture key"
        key.write_text("test fixture, not a private key")
        self.generate(dpf=True, ssh_key_path=key)
        readme = (self.output / "README.md").read_text()
        self.assertIn("13 VMs", readme)
        self.assertIn("--dpf-host-arch arm64", readme)
        self.assertIn("at least 300 GB", readme)
        self.assertIn("install_if_missing: true", readme)
        self.assertIn("Do not preinstall MicroK8s", readme)
        self.assertNotIn("<!-- NICO_HOST_BOOTSTRAP -->", readme)
        commands = (REPO_ROOT / "docs/examples/dsx/NICO_DPF_WORKSPACE.md").read_text().count("--name dante-local-run \\")
        self.assertGreater(commands, 0)
        self.assertEqual(readme.count('source="$SSH_KEY_PATH",target="$SSH_KEY_PATH",readonly'), commands)
        self.assertEqual(readme.count("127.0.0.1:9888:9888"), commands)
        (self.output / ".env").write_text("SSH_USER=preserve\nSSH_PASSWORD=\n")
        (self.output / "reports" / "keep.txt").write_text("previous run")
        self.generate(dpf=True, force=True)
        self.assertEqual((self.output / ".env").read_text(), "SSH_USER=preserve\nSSH_PASSWORD=\n")
        self.assertEqual((self.output / "reports" / "keep.txt").read_text(), "previous run")

    def test_cli_default_and_dpf_opt_out(self):
        # The non-DPF VM lab ran the NVUE DPU shim, which Dante no longer
        # ships, so a generated VM lifecycle defaults to DPF and only a
        # VM-free graph can opt out.
        for flags, expected in (
            ([], True),
            (["--dpf"], True),
            (["--no-vm-lifecycle"], False),
            (["--no-vm-lifecycle", "--no-dpf"], False),
        ):
            with patch("sys.argv", ["generator", "--workspace-name", "fixture", *flags]):
                args = parse_args()
                self.assertEqual(args.dpf, expected)
        with patch("sys.argv", ["generator", "--workspace-name", "fixture", "--no-dpf"]):
            with self.assertRaises(SystemExit), patch("sys.stderr"):
                parse_args()


if __name__ == "__main__":
    unittest.main()
