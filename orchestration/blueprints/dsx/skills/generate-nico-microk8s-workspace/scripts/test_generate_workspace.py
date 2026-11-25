#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

import json
import shlex
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

import yaml

from generate_workspace import get_scalar, remove_block, set_scalar, FULL_STACK_TEMPLATE, FULL_STACK_OUTPUT, generate_full_stack_workspace, examples_directory, workflow_directory


REPO_ROOT = Path(__file__).resolve().parents[5]
GIT_SHA = "10194c3fd71b94d77edf5053fdaa8dcadb2fbdda"


def template(name: str) -> str:
    path = workflow_directory(REPO_ROOT) / name
    if not path.is_file():
        path = examples_directory(REPO_ROOT) / name
    return path.read_text()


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




class WorkflowOrderingTest(unittest.TestCase):
    def test_ci_mock_data_cleanup_precedes_database_teardown(self) -> None:
        ci = REPO_ROOT / "blueprints/dsx/assets/ci"
        if not ci.is_dir():
            ci = REPO_ROOT / "ci"
        config = yaml.safe_load((ci / "workspaces/dsx/dante.yaml").read_text())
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
        for filename in (FULL_STACK_TEMPLATE, "dante-example-full-stack.yaml"):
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
        for filename in (FULL_STACK_TEMPLATE, "dante-example-full-stack.yaml"):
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
        for filename in (FULL_STACK_TEMPLATE, "dante-example-full-stack.yaml"):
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
