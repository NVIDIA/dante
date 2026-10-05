#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

import json
import shlex
import tempfile
import unittest
from pathlib import Path

import yaml

from generate_workspace import (
    ALL_VM_LIFECYCLE_STAGES,
    FULL_EXPECTED_MACHINE_COUNT,
    FULL_STACK_OUTPUT,
    FULL_STACK_TEMPLATE,
    REDUCED_EXPECTED_MACHINE_COUNT,
    WORKFLOW_FILES,
    apply_vm_partition,
    default_output,
    generate_full_stack_workspace,
    generate_workspace,
    get_scalar,
    remove_block,
    render_workflow,
    resolve_git_sha,
    resolve_ssh_key_path,
    set_scalar,
    strip_vm_lifecycle,
    validate_core_image_contract,
    validate_prerequisite_opt_outs,
    validate_repeat_deployment_contract,
    validate_selection,
    workspace_display_name,
    workspace_slug,
)

REPO_ROOT = Path(__file__).resolve().parents[5]
GIT_SHA = "10194c3fd71b94d77edf5053fdaa8dcadb2fbdda"


def template(name: str) -> str:
    return (REPO_ROOT / "docs/examples/dsx" / name).read_text()


def docker_commands(readme_template: str) -> int:
    """Count the Docker commands the README template renders, whatever its current wording."""
    count = template(readme_template).count("--name dante-local-run \\")
    assert count > 0, readme_template
    return count


def step_names(workflow: list) -> list[str]:
    return [step if isinstance(step, str) else step["name"] for step in workflow]


def step_config(workflow: list, task: str) -> dict:
    return next(step["config"] for step in workflow if isinstance(step, dict) and step["name"] == task)


class PathEditingTest(unittest.TestCase):
    SOURCE = (
        "tasks:\n"
        "  deploy-nico:\n"
        "    vm_lifecycle: true\n"
        "    # A comment between stages.\n"
        "    deploy-nico-vms:\n"
        "      machines: 3\n"
        "\n"
        "    validate-nico:\n"
        "      expected_machine_count: 3\n"
        "  destroy-nico:\n"
        "    vm_lifecycle: true\n"
    )

    def test_scalars_are_addressed_by_mapping_path(self) -> None:
        self.assertEqual(get_scalar(self.SOURCE, "tasks", "destroy-nico", "vm_lifecycle"), "true")
        edited = set_scalar(self.SOURCE, ("tasks", "deploy-nico", "vm_lifecycle"), False)
        self.assertEqual(get_scalar(edited, "tasks", "deploy-nico", "vm_lifecycle"), "false")
        self.assertEqual(get_scalar(edited, "tasks", "destroy-nico", "vm_lifecycle"), "true")
        with self.assertRaises(KeyError):
            set_scalar(self.SOURCE, ("tasks", "deploy-nico", "missing"), 1)

    def test_remove_block_keeps_siblings(self) -> None:
        edited = remove_block(self.SOURCE, "tasks", "deploy-nico", "deploy-nico-vms")
        self.assertNotIn("machines", edited)
        self.assertIn("    # A comment between stages.\n    validate-nico:\n", edited)

    def test_duplicate_keys_are_rejected(self) -> None:
        with self.assertRaisesRegex(ValueError, "more than once"):
            get_scalar(self.SOURCE + "  deploy-nico:\n    vm_lifecycle: false\n", "tasks", "deploy-nico", "vm_lifecycle")


class GenerateWorkspaceTest(unittest.TestCase):
    def assert_dpf_disabled(self, config: dict) -> None:
        for task, stages in (
            ("deploy-nico", ("build-nico-images", "prepare-nico-lab-config", "deploy-nico-prerequisites",
                             "deploy-nico-vms", "exercise-nico-machine-flow")),
            ("destroy-nico", ("destroy-nico-vms",)),
        ):
            if task not in config["tasks"]:
                continue
            settings = config["tasks"][task]
            self.assertFalse(settings["dpf_lifecycle"]["enabled"])
            for stage in stages:
                if stage in settings:
                    self.assertFalse(settings[stage]["dpf"]["enabled"], f"{task}.{stage}")
        if "deploy-nico" in config["tasks"]:
            environment = config["tasks"]["deploy-nico"]["deploy-nico-prerequisites"]["environment"]
            self.assertEqual(environment["NICO_SKIP_DPF"], "true")
            self.assertEqual(environment["NICO_SKIP_RMS"], "true")

    def render(self, source: str) -> str:
        return render_workflow(
            source,
            visualizer_port=8888,
            openapi_port=8091,
            kubernetes_proxy_port=18001,
            workspace_name="nico-workspace-1",
            target_host="nico-host-1",
            remote_user="username1",
            repository="https://github.com/example/infra-controller.git",
            revision="arm64",
            git_sha=GIT_SHA,
        )

    def test_render_workflow_enforces_block_on_exit_always(self) -> None:
        source = template("dante-deploy-nico-microk8s.yaml")
        rendered = self.render(source.replace("  block_on_exit: always", "  block_on_exit: never", 1))
        self.assertEqual(rendered.count("  block_on_exit: always"), 1)
        self.assertNotIn("  block_on_exit: never", rendered)

    def test_ci_source_uses_supported_vm_target_and_preserves_native_only_scope(self) -> None:
        revision = "956544eb66ab86b60df9452d9ec649a711f82304"
        for no_vm_lifecycle, target in ((False, "images-all"), (True, "images")):
            with self.subTest(no_vm_lifecycle=no_vm_lifecycle), tempfile.TemporaryDirectory() as temp_dir:
                output = Path(temp_dir) / "workspace"
                generate_workspace(
                    repo_root=REPO_ROOT, output=output, workspace_name="ci-source",
                    visualizer_port=8888, openapi_port=8091, force=False,
                    repository="https://github.com/ahunnargikar-nvidia/infra-controller.git",
                    revision=revision, git_sha=revision, no_vm_lifecycle=no_vm_lifecycle,
                )
                config = yaml.safe_load((output / "dante-deploy-nico-microk8s.yaml").read_text())
                task = config["tasks"]["deploy-nico"]
                self.assertEqual(task["build-nico-images"]["target"], target)
                self.assertEqual(task["build-nico-images"]["tag"], revision)
                self.assertEqual(task["checkout-nico-source"]["revision"], revision)
                self.assertFalse(task["build-nico-images"]["dpf"]["enabled"])
                self.assertEqual(task["build-nico-images"]["bfb_kernel_version"], "" if no_vm_lifecycle else "6.8.0-1064-nvidia-64k")
                if not no_vm_lifecycle:
                    publication = yaml.safe_load((REPO_ROOT / "docs/examples/dsx/images/dante.yaml").read_text())
                    profile = publication["workflows"]["images-inventory-ci-nico"][0]["config"]
                    self.assertEqual(profile["bfb_kernel_version"], task["build-nico-images"]["bfb_kernel_version"])
                    for key, selection in profile["image_registry"]["images"].items():
                        self.assertEqual(config["global"]["image_registry"]["images"][key], selection)
                        self.assertEqual(selection["tag"], revision[:12])

    def test_physical_bfb_kernel_can_be_selected_or_left_upstream(self) -> None:
        for revision, selection, expected in (
            (GIT_SHA, None, ""),
            ("956544eb66ab86b60df9452d9ec649a711f82304", "", ""),
            ("956544eb66ab86b60df9452d9ec649a711f82304", "6.8.0-1064-nvidia-64k", "6.8.0-1064-nvidia-64k"),
        ):
            with self.subTest(revision=revision, selection=selection), tempfile.TemporaryDirectory() as temp_dir:
                output = Path(temp_dir) / "workspace"
                generate_workspace(
                    repo_root=REPO_ROOT, output=output, workspace_name="kernel-selection",
                    visualizer_port=8888, openapi_port=8091, force=False,
                    repository="https://github.com/example/infra-controller.git",
                    revision=revision, git_sha=revision, bfb_kernel_version=selection,
                )
                config = yaml.safe_load((output / "dante-deploy-nico-microk8s.yaml").read_text())
                task = config["tasks"]["deploy-nico"]
                self.assertEqual(task["build-nico-images"]["bfb_kernel_version"], expected)
                self.assertEqual(task["build-nico-images"]["tag"], revision)

    def test_physical_bfb_kernel_rejects_incompatible_profiles_before_writing(self) -> None:
        for options, expected in (
            ({"no_vm_lifecycle": True}, "requires physical BFB builds"),
            ({"dpf": True}, "requires physical BFB builds"),
            ({"git_sha": GIT_SHA}, "target: images-all"),
            ({"bfb_kernel_version": "6.8.0-generic"}, "NVIDIA 64K kernel ABI"),
        ):
            with self.subTest(options=options), tempfile.TemporaryDirectory() as temp_dir:
                output = Path(temp_dir) / "workspace"
                arguments = dict(
                    repo_root=REPO_ROOT, output=output, workspace_name="bad-kernel-selection",
                    visualizer_port=8888, openapi_port=8091, force=False,
                    repository="https://github.com/example/infra-controller.git",
                    revision="956544eb66ab86b60df9452d9ec649a711f82304",
                    git_sha="956544eb66ab86b60df9452d9ec649a711f82304",
                    bfb_kernel_version="6.8.0-1064-nvidia-64k",
                )
                arguments.update(options)
                with self.assertRaisesRegex(ValueError, expected):
                    generate_workspace(**arguments)
                self.assertFalse(output.exists())

    def test_render_workflow_bounds_diagnostic_logs(self) -> None:
        source = template("dante-deploy-nico-microk8s.yaml")
        source = source.replace("      tail_lines: 200", "      tail_lines: -1", 1)
        source = source.replace("      follow_seconds: 0", "      follow_seconds: 30", 1)
        diagnose = yaml.safe_load(self.render(source))["tasks"]["deploy-nico"]["diagnose-nico"]
        self.assertEqual(diagnose["tail_lines"], 200)
        self.assertEqual(diagnose["follow_seconds"], 0)

    def test_renders_workspace_container_name_and_service_ports(self) -> None:
        with tempfile.TemporaryDirectory() as temp_dir:
            output = Path(temp_dir) / "nico-workspace-2"
            generate_workspace(
                repo_root=REPO_ROOT,
                output=output,
                workspace_name="nico-workspace-2",
                visualizer_port=8889,
                openapi_port=8092,
                kubernetes_proxy_port=18002,
                force=False,
                target_host="nico-host-2",
                remote_user="username2",
                repository="https://github.com/example/infra-controller.git",
                revision="arm64",
                git_sha=GIT_SHA,
                image_repository="registry.example.com/custom/dsx",
                chart_repository="oci://registry.example.com/custom/charts",
            )

            readme = (output / "README.md").read_text()
            commands = docker_commands("NICO_MICROK8S_WORKSPACE.md")
            self.assertEqual(readme.count("--name dante-local-run-nico-workspace-2 \\"), commands)
            self.assertNotIn("--name dante-local-run \\", readme)
            self.assertNotIn("DANTE_GLOBAL_BLOCKONEXIT", readme)
            self.assertEqual(readme.count("127.0.0.1:8889:8889"), commands)
            self.assertNotIn("127.0.0.1:8888", readme)
            self.assertNotIn("127.0.0.1:8092:8092", readme)
            self.assertIn("http://127.0.0.1:8889/proxy/nico-openapi/", readme)
            self.assertIn("--workspace-name nico-workspace-2", readme)
            self.assertIn("--visualizer-port 8889", readme)
            self.assertIn("--openapi-port 8092", readme)
            self.assertIn("--kubernetes-proxy-port 18002", readme)
            self.assertIn("--target-host nico-host-2", readme)
            self.assertIn("--remote-user username2", readme)
            self.assertIn("12-VM NICo managed-host lab", readme)
            self.assertIn("Prepare a new Ubuntu 22.04 or 24.04 target host", readme)
            self.assertGreaterEqual(readme.count("DPkg::Lock::Timeout=300"), 4)
            self.assertIn("NICO_HELMFILE_VERSION=1.7.4", readme)
            self.assertIn("TARGET_SSH=username2@nico-host-2", readme)
            self.assertIn("test -c /dev/kvm", readme)
            self.assertIn("test -c /dev/vhost-vsock", readme)
            self.assertIn("/home/username2/nico", readme)
            self.assertIn("$HOME/nico-workspace-2", readme)
            self.assertNotIn("username1@nico-host-1", readme)
            self.assertNotIn("/home/username1", readme)
            self.assertNotIn("$HOME/nico-workspace-1", readme)
            self.assertEqual(readme.count("SSH_KEY_PATH="), 1)
            self.assertNotIn('source="$SSH_KEY_PATH"', readme)

            self.assertEqual(sorted(path.name for path in output.glob("*.yaml")), sorted(WORKFLOW_FILES))
            texts = {name: (output / name).read_text() for name in WORKFLOW_FILES}
            configs = {name: yaml.safe_load(text) for name, text in texts.items()}
            for name, config in configs.items():
                self.assert_dpf_disabled(config)
                self.assertEqual(config["global"]["image_registry"]["repository"], "registry.example.com/custom/dsx")
                self.assertEqual(config["global"]["chart_registry"]["repository"], "oci://registry.example.com/custom/charts")
                if "deploy-nico" in config["tasks"]:
                    images = config["tasks"]["deploy-nico"]["build-nico-images"]["image_registry"]["images"]
                    self.assertEqual(images["nico"], {"path": "nico", "tag": GIT_SHA})
                    vm = config["tasks"]["deploy-nico"]["deploy-nico-vms"]
                    self.assertEqual(vm["bmc_source_repository"], "https://github.com/dsx-ai-factory/infra-controller.git")
                    canonical_vm = yaml.safe_load(template(name))["tasks"]["deploy-nico"]["deploy-nico-vms"]
                    self.assertEqual(vm["bmc_source_revision"], canonical_vm["bmc_source_revision"])
                    self.assertRegex(vm["bmc_source_revision"], r"^[0-9a-f]{40}$")
                    self.assertEqual(config["global"]["image_registry"]["images"]["nico-vm-bmc-mock"]["tag"], vm["bmc_source_revision"][:12])
                self.assertEqual(texts[name].count("  block_on_exit: always"), 1)
                self.assertEqual(config["global"]["block_on_exit"], "always")
                self.assertTrue(config["global"]["visualizer"]["enabled"])
                self.assertEqual(config["global"]["visualizer"]["port"], 8889)
                self.assertEqual(config["global"]["visualizer"]["openapi_proxy"]["local_port"], 8092)
                self.assertEqual(config["global"]["visualizer"]["nico_kubernetes_proxy"]["local_port"], 18002)
                self.assertEqual(config["ssh"]["ip_address"], "nico-host-2")
                self.assertEqual(config["ssh"]["ssh_key_path"], "")
                self.assertEqual(config["k8s"]["kubeconfig_path"], "/home/username2/.kube/config")
                self.assertNotIn("REPLACE_WITH_INFRA_CONTROLLER_GIT_SHA", texts[name])
                self.assertNotIn("nico-host-1", texts[name])
                self.assertNotIn("create_core_alias", texts[name])
                self.assertNotIn("nvmetal-carbide", texts[name])
                if "deploy-nico" in config["tasks"]:
                    self.assertEqual(config["tasks"]["deploy-nico"]["build-nico-images"]["target"], "images-arm64")
                    self.assertEqual(config["tasks"]["deploy-nico"]["validate-nico"]["api_validation_mode"], "lifecycle")

            deploy = configs["dante-deploy-nico-microk8s.yaml"]
            self.assertEqual(set(deploy["tasks"]), {"deploy-nico", "populate-mock-aifactory-data"})
            dn = deploy["tasks"]["deploy-nico"]
            self.assertEqual(dn["cluster_backend"], "microk8s")
            self.assertFalse(dn["dpf_lifecycle"]["enabled"])
            self.assertNotIn("rms_lifecycle", dn)
            self.assertTrue(dn["vm_lifecycle"])
            self.assertEqual((dn["max_retries"], dn["min_successes"]), (1, 1))
            self.assertEqual(dn["checkout-nico-source"]["repository"], "https://github.com/example/infra-controller.git")
            self.assertEqual(dn["checkout-nico-source"]["revision"], "arm64")
            self.assertEqual(dn["build-nico-images"]["tag"], GIT_SHA)
            self.assertEqual(dn["build-nico-images"]["registry"], "nico-host-2:5000/nico")
            self.assertEqual(dn["build-nico-images"]["builder_name"], "dante-nico-nico-host-2")
            self.assertFalse(dn["build-nico-images"]["include_machine_a_tron"])
            self.assertEqual(dn["deploy-nico-core"]["values"]["global.image.repository"], "nico-host-2:5000/nico/nico")
            self.assertEqual(dn["deploy-nico-prerequisites"]["environment"]["NICO_SKIP_DPF"], "true")
            self.assertEqual(dn["deploy-nico-prerequisites"]["environment"]["NICO_SKIP_RMS"], "true")
            self.assertEqual(dn["deploy-nico-openapi"]["container_name"], "dante-nico-openapi-nico-workspace-2")
            self.assertEqual(dn["deploy-nico-openapi"]["remote_port"], 8092)
            self.assertEqual(dn["prepare-nico-lab-config"]["site_name"], "nico-workspace-2-lab")
            self.assertEqual(dn["prepare-nico-lab-config"]["lab_admin_cidr"], "192.168.49.0/24")
            self.assertEqual(dn["install-nico-vm-prereqs"]["working_directory"], "/home/username2/nico/vm")
            self.assertEqual((dn["deploy-nico-vms"]["machines"], dn["deploy-nico-vms"]["force_inject"]), (3, 1))
            self.assertFalse(dn["exercise-nico-machine-flow"]["register_only"])
            self.assertEqual(dn["diagnose-nico"]["tail_lines"], 200)
            self.assertEqual(dn["diagnose-nico"]["follow_seconds"], 0)
            self.assertEqual(dn["validate-nico"]["api_validation_mode"], "lifecycle")
            self.assertEqual(dn["validate-nico"]["expected_machine_count"], FULL_EXPECTED_MACHINE_COUNT)
            self.assertEqual(dn["analyze-nico-run"]["title"], "NICo Workspace 2 Diagnostics")
            self.assertTrue(dn["analyze-nico-run"]["include_metrics"])
            workflows = deploy["workflows"]
            self.assertEqual(step_names(workflows["deploy-nico-microk8s"]), ["deploy-nico", "populate-mock-aifactory-data"])
            self.assertIn("nico/nico", step_config(workflows["deploy-nico-microk8s"], "deploy-nico")["validate-nico-registry"]["images"])
            cached = step_config(workflows["deploy-nico-microk8s-cached"], "deploy-nico")
            self.assertTrue(cached["build-nico-images"]["skip"])
            self.assertEqual(cached["deploy-nico-vms"]["pxe_artifact_base_image"], f"127.0.0.1:5000/nico/nico:{GIT_SHA}")

            destroy = configs["dante-destroy-nico-microk8s.yaml"]
            self.assertEqual(set(destroy["tasks"]), {"destroy-nico", "destroy-mock-aifactory-data"})
            dd = destroy["tasks"]["destroy-nico"]
            self.assertEqual(dd["run_when"], "always")
            self.assertTrue(dd["vm_lifecycle"])
            self.assertEqual(dd["destroy-nico-openapi"]["container_name"], "dante-nico-openapi-nico-workspace-2")
            self.assertEqual(dd["destroy-nico-lab"]["image_repository_prefix"], "nico-host-2:5000/nico")
            self.assertEqual(dd["destroy-nico-lab"]["build_cache_builder"], "dante-nico-nico-host-2")
            self.assertEqual(dd["deregister-nico-machines"]["site_name"], "nico-workspace-2-lab")
            self.assertTrue(dd["destroy-nico-registry"]["remove_data_volume"])
            self.assertEqual(
                step_names(destroy["workflows"]["destroy-nico-microk8s"]),
                ["destroy-mock-aifactory-data", "destroy-nico"],
            )
            warm = step_config(destroy["workflows"]["destroy-nico-microk8s-warm"], "destroy-nico")
            self.assertTrue(warm["destroy-nico-registry"]["skip"])
            self.assertTrue(warm["uninstall-nico-vm-prereqs"]["skip"])
            self.assertFalse(warm["destroy-nico-microk8s"]["reset"])

            combined = configs["dante-nico-microk8s.yaml"]
            self.assertEqual(
                step_names(combined["workflows"]["deploy-and-destroy-nico-microk8s"]),
                ["deploy-nico", "populate-mock-aifactory-data", "destroy-mock-aifactory-data", "destroy-nico"],
            )
            self.assertTrue(combined["tasks"]["deploy-nico"]["analyze-nico-run"]["skip"])
            self.assertTrue(combined["tasks"]["destroy-nico"]["analyze-nico-run"]["include_metrics"])

            self.assertEqual((output / ".env").read_text(), "SSH_USER=\nSSH_PASSWORD=\n")
            self.assertEqual((output / ".env").stat().st_mode & 0o777, 0o600)

    def test_generates_key_auth_configuration_and_read_only_mounts(self) -> None:
        with tempfile.TemporaryDirectory() as temp_dir:
            temp_path = Path(temp_dir)
            ssh_key = temp_path / "operator keys" / "id_ed25519"
            ssh_key.parent.mkdir()
            ssh_key.write_text("test-private-key-placeholder\n")
            ssh_key.chmod(0o600)
            output = temp_path / "nico-workspace-key-auth"

            generate_workspace(
                repo_root=REPO_ROOT,
                output=output,
                workspace_name="nico-workspace-key-auth",
                visualizer_port=8890,
                openapi_port=8093,
                kubernetes_proxy_port=18003,
                force=False,
                target_host="nico-host-key-auth",
                remote_user="username-key-auth",
                repository="https://github.com/example/infra-controller.git",
                revision="arm64",
                git_sha=GIT_SHA,
                ssh_key_path=ssh_key,
            )

            resolved_key = str(ssh_key.resolve())
            for name in WORKFLOW_FILES:
                workflow = (output / name).read_text()
                self.assertIn(f"  ssh_key_path: {json.dumps(resolved_key)}", workflow)

            readme = (output / "README.md").read_text()
            quoted_key = shlex.quote(resolved_key)
            self.assertIn(f"  --ssh-key-path {quoted_key} \\", readme)
            self.assertIn(f"SSH_KEY_PATH={quoted_key}", readme)
            self.assertEqual(
                readme.count(
                    '  --mount type=bind,source="$SSH_KEY_PATH",target="$SSH_KEY_PATH",readonly \\'
                ),
                docker_commands("NICO_MICROK8S_WORKSPACE.md"),
            )
            self.assertEqual((output / ".env").read_text(), "SSH_USER=\nSSH_PASSWORD=\n")

    def test_rejects_missing_ssh_key(self) -> None:
        with tempfile.TemporaryDirectory() as temp_dir:
            missing_key = Path(temp_dir) / "missing-key"
            with self.assertRaisesRegex(FileNotFoundError, "SSH private key is not a regular file"):
                resolve_ssh_key_path(missing_key)

    def test_apply_vm_partition_scales_validation_count(self) -> None:
        source = (
            "tasks:\n"
            "  deploy-nico:\n"
            "    deploy-nico-vms:\n"
            "      machines: 3\n"
            "      force_inject: 1\n"
            "    validate-nico:\n"
            "      expected_machine_count: 3\n"
        )
        rendered = yaml.safe_load(apply_vm_partition("test.yaml", source, machines=5, force_inject=2))
        stages = rendered["tasks"]["deploy-nico"]
        self.assertEqual(stages["deploy-nico-vms"], {"machines": 5, "force_inject": 2})
        self.assertEqual(stages["validate-nico"]["expected_machine_count"], 5)

    def test_machine_partition_reaches_generated_workspace(self) -> None:
        with tempfile.TemporaryDirectory() as temp_dir:
            output = Path(temp_dir) / "nico-partition"
            generate_workspace(
                repo_root=REPO_ROOT, output=output, workspace_name="nico-partition",
                visualizer_port=8895, openapi_port=8097, force=False, git_sha=GIT_SHA,
                machines=5, force_inject=2,
            )
            for name in ("dante-deploy-nico-microk8s.yaml", "dante-nico-microk8s.yaml"):
                dn = yaml.safe_load((output / name).read_text())["tasks"]["deploy-nico"]
                self.assertEqual((dn["deploy-nico-vms"]["machines"], dn["deploy-nico-vms"]["force_inject"]), (5, 2))
                self.assertEqual(dn["validate-nico"]["expected_machine_count"], 5)

    def test_normalizes_workspace_name_for_docker(self) -> None:
        self.assertEqual(workspace_slug(" NICo Workspace 2 "), "nico-workspace-2")
        self.assertEqual(default_output("nico-workspace-2"), Path.home() / "nico-workspace-2")
        self.assertEqual(workspace_display_name("nico-workspace-2"), "NICo Workspace 2")

    def test_uses_full_revision_as_git_sha_without_remote_lookup(self) -> None:
        self.assertEqual(resolve_git_sha("https://example.invalid/repo.git", GIT_SHA), GIT_SHA)

    def test_rejects_incomplete_explicit_git_sha(self) -> None:
        with self.assertRaisesRegex(ValueError, "40-character"):
            resolve_git_sha("https://example.invalid/repo.git", "main", "10194c3")

    def test_rejects_unexpected_stage_selection(self) -> None:
        name = "dante-deploy-nico-microk8s.yaml"
        source = template(name)
        validate_selection(name, source, dpf=False)
        for original, changed in (
            ("    vm_lifecycle: true\n", "    vm_lifecycle: false\n"),
            ("    vm_lifecycle: true\n", ""),
        ):
            with self.subTest(changed=changed), self.assertRaisesRegex(ValueError, "unexpected stage selection"):
                validate_selection(name, source.replace(original, changed, 1), dpf=False)
        with self.assertRaisesRegex(ValueError, "must define exactly"):
            validate_selection("dante-nico-microk8s.yaml", source, dpf=False)

    def test_reduced_workspace_deselects_and_drops_vm_lifecycle(self) -> None:
        with tempfile.TemporaryDirectory() as temp_dir:
            output = Path(temp_dir) / "nico-reduced"
            generate_workspace(
                repo_root=REPO_ROOT,
                output=output,
                workspace_name="nico-reduced",
                visualizer_port=8894,
                openapi_port=8096,
                force=False,
                target_host="nico-reduced-host",
                remote_user="reduced",
                repository="https://github.com/example/infra-controller.git",
                revision="arm64",
                git_sha=GIT_SHA,
                no_vm_lifecycle=True,
                minimum_disk_gb=100,
            )
            for name in WORKFLOW_FILES:
                config = yaml.safe_load((output / name).read_text())
                self.assert_dpf_disabled(config)
                for task in ("deploy-nico", "destroy-nico"):
                    if task not in config["tasks"]:
                        continue
                    stages = config["tasks"][task]
                    self.assertFalse(stages["vm_lifecycle"])
                    self.assertFalse(set(stages) & set(ALL_VM_LIFECYCLE_STAGES))
                for workflow in config["workflows"].values():
                    for step in workflow:
                        if isinstance(step, dict):
                            self.assertFalse(set(step.get("config", {})) & set(ALL_VM_LIFECYCLE_STAGES))
                if "deploy-nico" in config["tasks"]:
                    dn = config["tasks"]["deploy-nico"]
                    self.assertEqual(dn["build-nico-images"]["target"], "images")
                    self.assertEqual(dn["validate-nico"]["expected_machine_count"], REDUCED_EXPECTED_MACHINE_COUNT)
                    self.assertEqual(dn["validate-nico"]["api_validation_mode"], "probe")
                    self.assertEqual(dn["validate-nico"]["api_url"], "http://127.0.0.1:18388/readyz")
                    self.assertEqual(dn["validate-nico"]["api_expected_status"], 200)
                    full_validation = yaml.safe_load(template(name))["tasks"]["deploy-nico"]["validate-nico"]
                    for key, value in full_validation.items():
                        if key not in ("api_validation_mode", "expected_machine_count", "source_path"):
                            self.assertEqual(dn["validate-nico"][key], value, key)
                    self.assertEqual(dn["validate-nico-build-host"]["minimum_disk_gb"], 100)

    def test_reduced_probe_uses_configured_rest_forward_port(self) -> None:
        name = "dante-deploy-nico-microk8s.yaml"
        source = set_scalar(template(name), ("global", "visualizer", "nico_rest_proxy", "local_port"), 19388)
        reduced = strip_vm_lifecycle(name, source)
        validation = yaml.safe_load(reduced)["tasks"]["deploy-nico"]["validate-nico"]
        self.assertEqual(validation["api_url"], "http://127.0.0.1:19388/readyz")
        self.assertEqual(validation["api_expected_status"], 200)
        # Regeneration updates an existing probe without creating duplicate keys.
        changed = set_scalar(reduced, ("global", "visualizer", "nico_rest_proxy", "local_port"), 20388)
        regenerated = strip_vm_lifecycle(name, changed)
        self.assertEqual(regenerated.count("      api_url:"), 1)
        self.assertEqual(get_scalar(regenerated, "tasks", "deploy-nico", "validate-nico", "api_url"),
                         "http://127.0.0.1:20388/readyz")

    def test_reduced_probe_requires_rest_forward(self) -> None:
        name = "dante-deploy-nico-microk8s.yaml"
        source = set_scalar(template(name), ("global", "visualizer", "nico_rest_proxy", "enabled"), False)
        with self.assertRaisesRegex(ValueError, "requires the NICo REST forward"):
            strip_vm_lifecycle(name, source)

    def test_rejects_cached_deploy_that_builds_images(self) -> None:
        name = "dante-deploy-nico-microk8s.yaml"
        source = template(name).replace(
            "        build-nico-images:\n          skip: true\n", "", 1,
        )
        with self.assertRaisesRegex(ValueError, "must not build images"):
            validate_repeat_deployment_contract(name, source, "nico-host-1")

    def test_rejects_warm_destroy_that_removes_the_registry(self) -> None:
        name = "dante-destroy-nico-microk8s.yaml"
        source = template(name).replace(
            "        destroy-nico-registry:\n          skip: true\n", "", 1,
        )
        with self.assertRaisesRegex(ValueError, "must retain destroy-nico-registry"):
            validate_repeat_deployment_contract(name, source, "nico-host-1")

    def test_rejects_retired_core_image_alias(self) -> None:
        name = "dante-deploy-nico-microk8s.yaml"
        source = template(name).replace(
            "        global.image.repository: nico-host-1:5000/nico/nico",
            "        global.image.repository: nico-host-1:5000/nico/nvmetal-carbide",
            1,
        )
        with self.assertRaisesRegex(ValueError, "retired NICo Core image settings"):
            validate_core_image_contract(name, source, "nico-host-1")

    def test_rejects_missing_canonical_core_image_validation(self) -> None:
        name = "dante-deploy-nico-microk8s.yaml"
        source = template(name).replace("            - nico/nico\n", "", 1)
        with self.assertRaisesRegex(ValueError, "missing canonical NICo Core image settings"):
            validate_core_image_contract(name, source, "nico-host-1")

    def test_rejects_missing_rms_opt_out(self) -> None:
        name = "dante-deploy-nico-microk8s.yaml"
        source = template(name).replace('        NICO_SKIP_RMS: "true"\n', "", 1)
        with self.assertRaisesRegex(ValueError, "missing prerequisite opt-outs"):
            validate_prerequisite_opt_outs(name, source)

    def test_rejects_implicit_or_enabled_dpf_in_normal_profile(self) -> None:
        name = "dante-nico-microk8s.yaml"
        source = template(name)
        for task, settings in yaml.safe_load(source)["tasks"].items():
            for stage, options in settings.items():
                if not isinstance(options, dict) or "dpf" not in options:
                    continue
                for enabled in (None, True):
                    with self.subTest(task=task, stage=stage, enabled=enabled):
                        changed = (
                            remove_block(source, "tasks", task, stage, "dpf")
                            if enabled is None else
                            set_scalar(source, ("tasks", task, stage, "dpf", "enabled"), enabled)
                        )
                        with self.assertRaisesRegex(ValueError, f"{task}.{stage}.dpf.enabled"):
                            validate_prerequisite_opt_outs(name, changed)


class WorkflowOrderingTest(unittest.TestCase):
    def test_ci_mock_data_cleanup_precedes_database_teardown(self) -> None:
        config = yaml.safe_load((REPO_ROOT / "ci/workspaces/dsx/dante.yaml").read_text())
        for workflow in ("destroy-nico-microk8s", "deploy-and-destroy-nico-microk8s"):
            with self.subTest(workflow=workflow):
                steps = step_names(config["workflows"][workflow])
                self.assertLess(steps.index("destroy-mock-aifactory-data"), steps.index("destroy-nico"))


class FullStackTemplateTest(unittest.TestCase):
    """The full-stack template chains DSX Exchange, Launch Layer, and VMaaS as
    independent tasks (no orchestrator like deploy-nico), so it is copied and
    lightly rendered rather than validated stage-by-stage.
    """

    EXPECTED_TASKS = (
        "deploy-nico",
        "destroy-nico",
        "deploy-rms",
        "destroy-rms",
        "bootstrap-event-bus-vault",
        "deploy-event-bus",
        "wire-nico-event-bus",
        "validate-event-bus",
        "deploy-cnpg-operator",
        "deploy-launch-layer-csc",
        "deploy-launch-layer-dh",
        "validate-launch-layer-csc",
        "validate-launch-layer-dh",
        "deploy-kamaji",
        "install-vmaas-host-qemu",
        "create-vmaas-tenant-control-plane",
        "provision-vmaas-vm",
        "validate-vmaas-tenant",
    )

    def test_template_is_valid_yaml_with_expected_tasks_and_workflow(self) -> None:
        config = yaml.safe_load(template(FULL_STACK_TEMPLATE))
        for task in self.EXPECTED_TASKS:
            with self.subTest(task=task):
                self.assertIn(task, config["tasks"])
        deploy_steps = step_names(config["workflows"]["deploy-nico-full-stack"])
        for task in self.EXPECTED_TASKS:
            with self.subTest(task=task):
                if task in ("destroy-nico", "destroy-rms"):
                    continue
                self.assertIn(task, deploy_steps)
        # NICo/DPF and RMS must land before the dependent DSX Exchange chain,
        # which must land before Launch Layer, which must land before VMaaS.
        self.assertLess(deploy_steps.index("deploy-rms"), deploy_steps.index("bootstrap-event-bus-vault"))
        self.assertLess(deploy_steps.index("validate-event-bus"), deploy_steps.index("deploy-cnpg-operator"))
        self.assertLess(deploy_steps.index("validate-launch-layer-dh"), deploy_steps.index("deploy-kamaji"))

    def test_rms_teardown_stops_nico_before_removing_services_and_cluster(self) -> None:
        config = yaml.safe_load(template(FULL_STACK_TEMPLATE))
        steps = config["workflows"]["destroy-nico-full-stack"]
        self.assertEqual(step_names(steps), ["destroy-nico", "destroy-rms", "destroy-nico"])
        self.assertEqual(steps[0]["config"]["phase"], "applications")
        self.assertEqual(steps[-1]["config"]["phase"], "infrastructure")
        self.assertFalse(config["tasks"]["destroy-nico"]["best_effort"])
        self.assertFalse(config["tasks"]["destroy-rms"]["clients_detached"])
        for name in ("destroy-nico", "destroy-rms"):
            self.assertEqual(config["tasks"][name]["run_when"], "healthy")

    def test_full_stack_seeds_registry_credentials_before_waiting_for_pods(self) -> None:
        for filename in (FULL_STACK_TEMPLATE, "dante-acwrenn-full-stack.yaml"):
            with self.subTest(filename=filename):
                config = yaml.safe_load(template(filename))
                steps = step_names(config["workflows"]["deploy-nico-full-stack"])
                self.assertLess(steps.index("bootstrap-event-bus-vault"), steps.index("seed-event-bus-ngc-creds"))
                self.assertLess(steps.index("seed-event-bus-ngc-creds"), steps.index("deploy-event-bus"))
                self.assertEqual(steps.count("seed-event-bus-ngc-creds"), 1)
                self.assertLess(steps.index("seed-launch-layer-dh-credentials"), steps.index("deploy-launch-layer-dh"))
                self.assertIn("api_key", config["ngc"])
                for task in ("deploy-event-bus", "deploy-launch-layer-csc", "deploy-launch-layer-dh", "enable-vmaas-dh-services"):
                    # A named custom secret is caller-managed; these examples use
                    # the automatically reconciled NVCR cache credential.
                    self.assertFalse(config["tasks"][task]["image_build"].get("pull_secret"))

    def assert_full_stack_bootstrap_order(self, config: dict) -> None:
        steps = step_names(config["workflows"]["deploy-nico-full-stack"])
        for prerequisite, consumer in (
            ("seed-event-bus-ngc-creds", "apply-event-bus-jetstream-crds"),
            ("apply-event-bus-jetstream-crds", "deploy-event-bus"),
            ("deploy-event-bus", "apply-event-bus-cert-resources"),
            ("enable-vault-agent-injector", "seed-csc-db-credentials"),
            ("seed-csc-db-credentials", "apply-csc-resources"),
            ("apply-csc-resources", "deploy-launch-layer-csc"),
        ):
            self.assertLess(steps.index(prerequisite), steps.index(consumer))

    def test_full_stack_bootstraps_crds_and_vault_passwords_before_consumers(self) -> None:
        for filename in (FULL_STACK_TEMPLATE, "dante-acwrenn-full-stack.yaml"):
            with self.subTest(filename=filename):
                self.assert_full_stack_bootstrap_order(yaml.safe_load(template(filename)))

    def assert_vmaas_fresh_bootstrap_order(self, config: dict) -> None:
        steps = step_names(config["workflows"]["deploy-nico-full-stack"])
        # These are prerequisites of real task waits, rather than a complete
        # fixed ordering: SDN permits the first worker to become Ready; the
        # worker permits KubeVirt/CDI to deploy; the image service and golden
        # image permit an actual VM request to complete on a fresh tenant.
        for prerequisite, consumer in (
            ("create-vmaas-tenant-control-plane", "mirror-vmaas-tenant-kubeconfig"),
            ("mirror-vmaas-tenant-kubeconfig", "apply-vmaas-tenant-resources"),
            ("apply-vmaas-tenant-resources", "install-vmaas-tenant-sdn"),
            ("install-vmaas-tenant-sdn", "provision-vmaas-tenant-worker"),
            ("provision-vmaas-tenant-worker", "install-vmaas-tenant-virtualization"),
            ("install-vmaas-tenant-virtualization", "enable-vmaas-dh-services"),
            ("enable-vmaas-dh-services", "create-vmaas-vm-image"),
            ("create-vmaas-vm-image", "provision-vmaas-vm"),
            ("provision-vmaas-vm", "validate-vmaas-tenant"),
        ):
            with self.subTest(prerequisite=prerequisite, consumer=consumer):
                self.assertEqual(steps.count(prerequisite), 1)
                self.assertEqual(steps.count(consumer), 1)
                self.assertLess(steps.index(prerequisite), steps.index(consumer))

    def test_full_stack_bootstraps_workers_and_vm_services_before_consumers(self) -> None:
        for filename in (FULL_STACK_TEMPLATE, "dante-acwrenn-full-stack.yaml"):
            with self.subTest(filename=filename):
                self.assert_vmaas_fresh_bootstrap_order(yaml.safe_load(template(filename)))

    def test_generate_full_stack_workspace_renders_target_and_block_on_exit(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            output = Path(tmp) / "ws"
            generate_full_stack_workspace(
                repo_root=REPO_ROOT,
                output=output,
                force=False,
                target_host="station.example.com",
                remote_user="vm",
                ssh_key_path=None,
                ssh_port=22220,
                visualizer_port=8888,
                image_repository="registry.example.com/full-stack",
                chart_repository="oci://registry.example.com/full-stack-charts",
            )
            rendered = (output / FULL_STACK_OUTPUT).read_text()
        config = yaml.safe_load(rendered)
        self.assertEqual(config["global"]["block_on_exit"], "always")
        self.assertEqual(config["global"]["image_registry"]["repository"], "registry.example.com/full-stack")
        self.assertEqual(config["global"]["chart_registry"]["repository"], "oci://registry.example.com/full-stack-charts")
        self.assert_full_stack_bootstrap_order(config)
        self.assert_vmaas_fresh_bootstrap_order(config)
        self.assertEqual(config["ssh"]["ip_address"], "station.example.com")
        self.assertEqual(config["ssh"]["port"], 22220)
        self.assertEqual(config["ssh"]["user"], "vm")
        self.assertNotIn("TARGET_HOST", rendered)
        self.assertNotIn("REMOTE_USER", rendered)

    def test_generate_full_stack_workspace_requires_force_to_overwrite(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            output = Path(tmp) / "ws"
            kwargs = dict(
                repo_root=REPO_ROOT,
                output=output,
                target_host="station.example.com",
                remote_user="vm",
                ssh_key_path=None,
                ssh_port=22220,
            )
            generate_full_stack_workspace(force=True, **kwargs)
            with self.assertRaises(FileExistsError):
                generate_full_stack_workspace(force=False, **kwargs)


if __name__ == "__main__":
    unittest.main()
