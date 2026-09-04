#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

import json
import shlex
import tempfile
import unittest
from pathlib import Path

from generate_workspace import (
    FULL_EXPECTED_MACHINE_COUNT,
    REDUCED_EXPECTED_MACHINE_COUNT,
    VM_LIFECYCLE_TASKS,
    WORKFLOW_FILES,
    apply_vm_partition,
    default_output,
    generate_workspace,
    render_workflow,
    resolve_git_sha,
    resolve_ssh_key_path,
    validate_core_image_contract,
    validate_prerequisite_opt_outs,
    validate_repeat_deployment_contract,
    validate_vm_lifecycle,
    workspace_display_name,
    workspace_slug,
)


class GenerateWorkspaceTest(unittest.TestCase):
    def test_render_workflow_enforces_block_on_exit_always(self) -> None:
        repo_root = Path(__file__).resolve().parents[5]
        source = (repo_root / "docs/examples/dsx/dante-deploy-nico-microk8s.yaml").read_text()
        source = source.replace("  block_on_exit: always", "  block_on_exit: never", 1)

        rendered = render_workflow(
            source,
            visualizer_port=8888,
            openapi_port=8091,
            kubernetes_proxy_port=18001,
            workspace_name="nico-workspace-1",
            target_host="nico-host-1",
            remote_user="username1",
            repository="https://github.com/example/infra-controller.git",
            revision="arm64",
            git_sha="10194c3fd71b94d77edf5053fdaa8dcadb2fbdda",
        )

        self.assertEqual(rendered.count("  block_on_exit: always"), 1)
        self.assertNotIn("  block_on_exit: never", rendered)

    def test_render_workflow_bounds_diagnostic_logs(self) -> None:
        repo_root = Path(__file__).resolve().parents[5]
        source = (repo_root / "docs/examples/dsx/dante-deploy-nico-microk8s.yaml").read_text()
        source = source.replace("    tail_lines: 200", "    tail_lines: -1", 1)
        source = source.replace("    follow_seconds: 0", "    follow_seconds: 30", 1)

        rendered = render_workflow(
            source,
            visualizer_port=8888,
            openapi_port=8091,
            kubernetes_proxy_port=18001,
            workspace_name="nico-workspace-1",
            target_host="nico-host-1",
            remote_user="username1",
            repository="https://github.com/example/infra-controller.git",
            revision="arm64",
            git_sha="10194c3fd71b94d77edf5053fdaa8dcadb2fbdda",
        )

        self.assertIn("    tail_lines: 200\n", rendered)
        self.assertIn("    follow_seconds: 0\n", rendered)
        self.assertNotIn("    tail_lines: -1\n", rendered)
        self.assertNotIn("    follow_seconds: 30\n", rendered)

    def test_renders_workspace_container_name_and_service_ports(self) -> None:
        repo_root = Path(__file__).resolve().parents[5]
        with tempfile.TemporaryDirectory() as temp_dir:
            output = Path(temp_dir) / "nico-workspace-2"
            generate_workspace(
                repo_root=repo_root,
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
                git_sha="10194c3fd71b94d77edf5053fdaa8dcadb2fbdda",
            )

            readme = (output / "README.md").read_text()
            self.assertEqual(readme.count("--name dante-local-run-nico-workspace-2 \\"), 10)
            self.assertNotIn("--name dante-local-run \\", readme)
            self.assertNotIn("DANTE_GLOBAL_BLOCKONEXIT", readme)
            self.assertEqual(readme.count("127.0.0.1:8889:8889"), 10)
            self.assertNotIn("127.0.0.1:8888", readme)
            self.assertNotIn("127.0.0.1:8092:8092", readme)
            self.assertIn("http://127.0.0.1:8889/proxy/nico-openapi/", readme)
            self.assertIn("--workflow destroy-nico-openapi-only", readme)
            self.assertIn("/proxy/nico-rest/", readme)
            self.assertIn("/proxy/nico-temporal/", readme)
            self.assertIn("/proxy/nico-keycloak/", readme)
            self.assertIn("--workspace-name nico-workspace-2", readme)
            self.assertIn("--visualizer-port 8889", readme)
            self.assertIn("--openapi-port 8092", readme)
            self.assertIn("--kubernetes-proxy-port 18002", readme)
            self.assertIn("--target-host nico-host-2", readme)
            self.assertIn("--remote-user username2", readme)
            self.assertIn("--workflow populate-mock-aifactory-data", readme)
            self.assertIn("--workflow deploy-nico-microk8s-cached", readme)
            self.assertIn("--workflow destroy-nico-microk8s-warm", readme)
            self.assertIn("nico/machine-a-tron", readme)
            self.assertIn("fixed platform `linux/amd64`", readme)
            self.assertIn("12-VM NICo managed-host lab", readme)
            self.assertIn("192.168.49.1:5000", readme)
            self.assertIn("MetalLB uses the separate `192.168.176.0/24` range", readme)
            self.assertIn("Prepare a new Ubuntu 22.04 or 24.04 target host", readme)
            self.assertIn("docker-ce docker-ce-cli containerd.io docker-buildx-plugin", readme)
            self.assertGreaterEqual(readme.count("DPkg::Lock::Timeout=300"), 4)
            self.assertIn("sudo systemctl enable --now ssh docker &&", readme)
            self.assertIn("do not delete APT or dpkg\nlock files", readme)
            self.assertIn("NICO_HELMFILE_VERSION=1.7.4", readme)
            self.assertIn("helmfile_${NICO_HELMFILE_VERSION}_linux_${NICO_HELMFILE_ARCH}.tar.gz", readme)
            self.assertIn("sha256sum -c selected-checksum.txt", readme)
            self.assertIn("helmfile --version", readme)
            self.assertIn("optional block from the target host", readme)
            self.assertIn("TARGET_SSH=username2@nico-host-2", readme)
            self.assertIn('SSH_KEY_PATH="$HOME/.ssh/id_ed25519"', readme)
            self.assertIn('Refusing to overwrite an existing SSH key: $SSH_KEY_PATH', readme)
            self.assertIn('ssh -i "$SSH_KEY_PATH" "$TARGET_SSH"', readme)
            self.assertNotIn("cpu-checker", readme)
            self.assertNotIn("kvm-ok", readme)
            self.assertIn("test -c /dev/kvm", readme)
            self.assertIn("test -c /dev/vhost-vsock", readme)
            self.assertIn("sudo -n true", readme)
            self.assertIn("/home/username2/nico", readme)
            self.assertIn("username2@nico-host-2", readme)
            self.assertIn("$HOME/nico-workspace-2", readme)
            self.assertNotIn("username1@nico-host-1", readme)
            self.assertNotIn("/home/username1", readme)
            self.assertNotIn("$HOME/nico-workspace-1", readme)
            self.assertIn("--resume\n", readme)
            self.assertIn("--resume-report <run-id> \\", readme)
            self.assertIn("--resume-from deploy-nico-vms", readme)
            self.assertIn("checkpoints/000000.json", readme)
            self.assertEqual(readme.count("SSH_KEY_PATH="), 1)
            self.assertNotIn('source="$SSH_KEY_PATH"', readme)

            self.assertEqual(
                sorted(path.name for path in output.glob("*.yaml")),
                sorted(WORKFLOW_FILES),
            )

            for name in WORKFLOW_FILES:
                workflow = (output / name).read_text()
                self.assertEqual(workflow.count("  block_on_exit: always"), 1)
                self.assertNotIn("  block_on_exit: never", workflow)
                self.assertIn("    port: 8889", workflow)
                self.assertIn("    include_system_artifacts: true", workflow)
                self.assertIn("    include_metrics: true", workflow)
                self.assertRegex(workflow, r"(?m)^  analyze-nico-run:\n    run_when: always$")
                self.assertNotIn("container_name: dante-nico-openapi\n", workflow)
                self.assertNotIn("REPLACE_WITH_INFRA_CONTROLLER_GIT_SHA", workflow)
                self.assertIn('  ssh_key_path: ""', workflow)

            deploy = (output / "dante-deploy-nico-microk8s.yaml").read_text()
            self.assertRegex(deploy, r"(?m)^  diagnose-nico:\n    run_when: always$")
            self.assertRegex(deploy, r"(?m)^  validate-nico:\n    run_when: always$")
            self.assertIn("    api_validation_mode: lifecycle", deploy)
            self.assertNotIn("validate-nico-api", deploy)
            self.assertNotIn("lifecycle_timeout_seconds:", deploy)
            self.assertNotIn("require_task_identifiers:", deploy)
            self.assertNotIn("    capabilities:\n", deploy)
            self.assertIn("diagnose-nico:\n    run_when: always\n    source_path: /home/username2/nico/infra-controller-fork-dante-lab", deploy)
            self.assertIn("container_name: dante-nico-openapi-nico-workspace-2", deploy)
            self.assertIn("site_name: nico-workspace-2-lab", deploy)
            self.assertIn("title: NICo Workspace 2 Diagnostics", deploy)
            self.assertIn("remote_port: 8092", deploy)
            self.assertIn("local_port: 8092", deploy)
            self.assertIn("path: /proxy/nico-openapi/", deploy)
            self.assertIn("path: /proxy/nico-rest/", deploy)
            self.assertIn("nico_ui:\n      enabled: true\n      path: /nico-ui/", deploy)
            self.assertIn("development_auth:\n        enabled: true\n        client_id: ncx-service", deploy)
            self.assertIn("path: /proxy/nico-k8s/", deploy)
            self.assertNotIn("deploy-nico-ui", deploy)
            self.assertIn("path: /proxy/nico-temporal/", deploy)
            self.assertIn("path: /proxy/nico-keycloak/", deploy)
            self.assertIn("serve-nico-openapi:\n    - checkout-nico-source\n    - deploy-nico-openapi", deploy)
            self.assertIn("  deploy-nico-microk8s-cached:\n", deploy)
            cached = deploy.split("  deploy-nico-microk8s-cached:\n", 1)[1]
            self.assertNotIn("build-nico-images", cached)
            self.assertIn(
                "    - deploy-nico-registry\n    - name: validate-nico-registry\n",
                cached,
            )
            self.assertIn(
                "        pxe_artifact_base_image: 127.0.0.1:5000/nico/nico:10194c3fd71b94d77edf5053fdaa8dcadb2fbdda",
                cached,
            )
            self.assertIn("        image_registry: nico-host-2:5000/nico", cached)
            self.assertIn("        image_tag: 10194c3fd71b94d77edf5053fdaa8dcadb2fbdda", cached)
            self.assertIn("    - deploy-nico-rest\n    - deploy-nico-openapi\n    - deploy-nico-flow", deploy)
            self.assertIn("ip_address: nico-host-2", deploy)
            self.assertIn("repository: https://github.com/example/infra-controller.git", deploy)
            self.assertIn("revision: arm64", deploy)
            self.assertIn("kubeconfig_path: /home/username2/.kube/config", deploy)
            self.assertIn("tag: 10194c3fd71b94d77edf5053fdaa8dcadb2fbdda", deploy)
            self.assertIn("temporal_service_name: temporal-web\n    temporal_service_port: 8080", deploy)
            self.assertIn("keycloak_service_namespace: nico-rest", deploy)
            self.assertIn("  populate-mock-aifactory-data:\n    # This deploy-all template", deploy)
            self.assertIn("    confirm: true", deploy)
            self.assertIn("    require_all_databases: false", deploy)
            self.assertIn("workflows:\n  populate-mock-aifactory-data:\n    - populate-mock-aifactory-data", deploy)
            self.assertIn(
                "    - deploy-nico-site-agent\n"
                "    - install-nico-vm-prereqs\n"
                "    - deploy-nico-vms\n"
                "    - exercise-nico-machine-flow\n"
                "    - nico-add-machine-a-tron-instance\n"
                "    - populate-mock-aifactory-data\n"
                "    - diagnose-nico",
                deploy,
            )

            combined = (output / "dante-nico-microk8s.yaml").read_text()
            for workflow, expected_validations in ((deploy, 2), (combined, 1)):
                self.assertNotIn("create_core_alias", workflow)
                self.assertNotIn("nvmetal-carbide", workflow)
                self.assertIn("    registry: nico-host-2:5000/nico\n", workflow)
                self.assertIn(
                    "      global.image.repository: nico-host-2:5000/nico/nico\n",
                    workflow,
                )
                self.assertEqual(workflow.count("          - nico/nico\n"), expected_validations)
                self.assertIn("    tail_lines: 200\n", workflow)
                self.assertIn("    follow_seconds: 0\n", workflow)
                self.assertIn("    include_machine_a_tron: true", workflow)
                self.assertRegex(
                    workflow,
                    r"(?m)^  nico-add-machine-a-tron-instance:\n"
                    r"(?:    #.*\n)?    instances: 10\n"
                    r"    namespace: nico-mat$",
                )
                self.assertEqual(workflow.count("          - nico/machine-a-tron\n"), expected_validations)
                self.assertIn("      - nico-mat\n", workflow)
                self.assertIn("      - name: nico-mat\n", workflow)
                self.assertIn(
                    "  install-nico-vm-prereqs:\n"
                    "    working_directory: /home/username2/nico/vm\n"
                    "    runtime_user_id: 0\n",
                    workflow,
                )
                self.assertIn(
                    "  prepare-nico-lab-config:\n"
                    "    source_path: /home/username2/nico/infra-controller-fork\n"
                    "    output_path: /home/username2/nico/infra-controller-fork-dante-lab\n"
                    "    replace_existing: true\n"
                    "    site_name: nico-workspace-2-lab\n"
                    "    metallb_internal_range: 192.168.176.200-192.168.176.220\n"
                    "    metallb_external_range: 192.168.176.221-192.168.176.230\n"
                    "    lab_admin_cidr: 192.168.49.0/24\n"
                    "    lab_oob_cidr: 192.168.50.0/24\n",
                    workflow,
                )
                self.assertIn(
                    "  deploy-nico-vms:\n"
                    "    working_directory: /home/username2/nico/vm\n"
                    "    infra_controller_path: /home/username2/nico/infra-controller-fork-dante-lab\n"
                    "    kubeconfig_path: /home/username2/.kube/config\n"
                    "    kubectl_path: /snap/microk8s/current/kubectl\n"
                    "    machines: 3\n"
                    "    force_inject: 1\n",
                    workflow,
                )
                self.assertIn(
                    "  exercise-nico-machine-flow:\n"
                    "    working_directory: /home/username2/nico/vm\n"
                    "    source_path: /home/username2/nico/infra-controller-fork-dante-lab\n"
                    "    site_name: nico-workspace-2-lab\n"
                    "    register_only: false\n"
                    "    max_retries: 1\n"
                    "    min_successes: 1\n",
                    workflow,
                )
                self.assertIn(
                    f"    expected_machine_count: {FULL_EXPECTED_MACHINE_COUNT}\n",
                    workflow,
                )

            self.assertRegex(combined, r"(?m)^  diagnose-nico:\n    run_when: always$")
            self.assertRegex(combined, r"(?m)^  validate-nico:\n    run_when: always$")
            self.assertIn("    api_validation_mode: lifecycle", combined)
            self.assertNotIn("validate-nico-api", combined)
            self.assertIn("  deploy-nico-openapi:\n", combined)
            self.assertIn("    - deploy-nico-rest\n    - deploy-nico-openapi\n    - deploy-nico-flow", combined)
            self.assertIn(
                "    - validate-nico\n    - destroy-nico-openapi\n",
                combined,
            )
            self.assertIn("  populate-mock-aifactory-data:\n    # This combined template", combined)
            self.assertIn("    require_all_databases: false", combined)
            self.assertIn(
                "    - deploy-nico-site-agent\n"
                "    - install-nico-vm-prereqs\n"
                "    - deploy-nico-vms\n"
                "    - exercise-nico-machine-flow\n"
                "    - nico-add-machine-a-tron-instance\n"
                "    - populate-mock-aifactory-data\n"
                "    - diagnose-nico",
                combined,
            )
            self.assertIn("    - destroy-nico-core\n    - destroy-mock-aifactory-data\n    - destroy-nico-prerequisites", combined)

            destroy = (output / "dante-destroy-nico-microk8s.yaml").read_text()
            self.assertIn("  destroy-nico-openapi:\n", destroy)
            for workflow in (destroy, combined):
                self.assertIn(
                    "  destroy-nico-machine-a-tron:\n"
                    "    run_when: always\n"
                    "    confirm: true\n"
                    "    source_path: /home/username2/nico/infra-controller-fork-dante-lab\n"
                    "    namespace: nico-mat\n"
                    "    delete_namespace: true\n"
                    "    wait_timeout_seconds: 300",
                    workflow,
                )
                self.assertIn(
                    "    - destroy-nico-openapi\n"
                    "    - destroy-nico-machine-a-tron\n"
                    "    - deregister-nico-machines\n"
                    "    - destroy-nico-vms\n"
                    "    - destroy-nico-site-agent",
                    workflow,
                )
                self.assertIn(
                    "  destroy-nico-vms:\n"
                    "    run_when: always\n"
                    "    working_directory: /home/username2/nico/vm\n"
                    "    kubeconfig_path: /home/username2/.kube/config\n"
                    "    kubectl_path: /snap/microk8s/current/kubectl\n",
                    workflow,
                )
                self.assertIn(
                    "  uninstall-nico-vm-prereqs:\n"
                    "    run_when: always\n"
                    "    working_directory: /home/username2/nico/vm\n"
                    "    runtime_user_id: 0\n",
                    workflow,
                )
                self.assertIn(
                    "    - destroy-nico-registry\n"
                    "    - uninstall-nico-vm-prereqs\n"
                    "    - analyze-nico-run",
                    workflow,
                )
            self.assertIn("    - destroy-nico-core\n    - destroy-mock-aifactory-data\n    - destroy-nico-prerequisites", destroy)
            self.assertNotIn("nico-add-machine-a-tron-instance", destroy)
            warm = destroy.split("  destroy-nico-microk8s-warm:\n", 1)[1]
            self.assertNotIn("destroy-nico-registry", warm)
            self.assertNotIn("uninstall-nico-vm-prereqs", warm)
            self.assertIn("        remove_source: false", warm)
            self.assertIn("        remove_images: false", warm)
            self.assertIn("        remove_build_cache: false", warm)
            self.assertIn("        reset: false", warm)
            self.assertIn("        remove_snap: false", warm)

            self.assertEqual((output / ".env").read_text(), "SSH_USER=\nSSH_PASSWORD=\n")
            self.assertEqual((output / ".env").stat().st_mode & 0o777, 0o600)

    def test_generates_key_auth_configuration_and_read_only_mounts(self) -> None:
        repo_root = Path(__file__).resolve().parents[5]
        with tempfile.TemporaryDirectory() as temp_dir:
            temp_path = Path(temp_dir)
            ssh_key = temp_path / "operator keys" / "id_ed25519"
            ssh_key.parent.mkdir()
            ssh_key.write_text("test-private-key-placeholder\n")
            ssh_key.chmod(0o600)
            output = temp_path / "nico-workspace-key-auth"

            generate_workspace(
                repo_root=repo_root,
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
                git_sha="10194c3fd71b94d77edf5053fdaa8dcadb2fbdda",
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
                10,
            )
            self.assertEqual((output / ".env").read_text(), "SSH_USER=\nSSH_PASSWORD=\n")

    def test_rejects_missing_ssh_key(self) -> None:
        with tempfile.TemporaryDirectory() as temp_dir:
            missing_key = Path(temp_dir) / "missing-key"
            with self.assertRaisesRegex(FileNotFoundError, "SSH private key is not a regular file"):
                resolve_ssh_key_path(missing_key)

    def test_apply_vm_partition_scales_validation_count(self) -> None:
        source = (
            "  deploy-nico-vms:\n"
            "    machines: 3\n"
            "    force_inject: 1\n"
            "  validate-nico:\n"
            "    expected_machine_count: 13\n"
        )
        rendered = apply_vm_partition("test.yaml", source, machines=5, force_inject=2)
        self.assertIn("    machines: 5\n", rendered)
        self.assertIn("    force_inject: 2\n", rendered)
        self.assertIn("    expected_machine_count: 15\n", rendered)

    def test_normalizes_workspace_name_for_docker(self) -> None:
        self.assertEqual(workspace_slug(" NICo Workspace 2 "), "nico-workspace-2")
        self.assertEqual(default_output("nico-workspace-2"), Path.home() / "nico-workspace-2")
        self.assertEqual(workspace_display_name("nico-workspace-2"), "NICo Workspace 2")

    def test_uses_full_revision_as_git_sha_without_remote_lookup(self) -> None:
        git_sha = "10194c3fd71b94d77edf5053fdaa8dcadb2fbdda"
        self.assertEqual(resolve_git_sha("https://example.invalid/repo.git", git_sha), git_sha)

    def test_rejects_incomplete_explicit_git_sha(self) -> None:
        with self.assertRaisesRegex(ValueError, "40-character"):
            resolve_git_sha("https://example.invalid/repo.git", "main", "10194c3")

    def test_rejects_missing_vm_lifecycle_task(self) -> None:
        repo_root = Path(__file__).resolve().parents[5]
        name = "dante-deploy-nico-microk8s.yaml"
        source = (repo_root / "docs/examples/dsx" / name).read_text()
        source = source.replace("    - deploy-nico-vms\n", "", 1)

        with self.assertRaisesRegex(ValueError, "missing its NICo VM lifecycle"):
            validate_vm_lifecycle(name, source)

    def test_reduced_workspace_removes_configured_cached_vm_invocation(self) -> None:
        repo_root = Path(__file__).resolve().parents[5]
        with tempfile.TemporaryDirectory() as temp_dir:
            output = Path(temp_dir) / "nico-reduced"
            generate_workspace(
                repo_root=repo_root,
                output=output,
                workspace_name="nico-reduced",
                visualizer_port=8894,
                openapi_port=8096,
                force=False,
                target_host="nico-reduced-host",
                remote_user="reduced",
                repository="https://github.com/example/infra-controller.git",
                revision="arm64",
                git_sha="10194c3fd71b94d77edf5053fdaa8dcadb2fbdda",
                no_vm_lifecycle=True,
            )
            for name in WORKFLOW_FILES:
                workflow = (output / name).read_text()
                for task in ("install-nico-vm-prereqs", "deploy-nico-vms", "destroy-nico-vms", "uninstall-nico-vm-prereqs"):
                    self.assertNotIn(task, workflow)

    def test_rejects_cached_deploy_that_builds_images(self) -> None:
        repo_root = Path(__file__).resolve().parents[5]
        name = "dante-deploy-nico-microk8s.yaml"
        source = (repo_root / "docs/examples/dsx" / name).read_text()
        source = source.replace(
            "  deploy-nico-microk8s-cached:\n    - checkout-nico-source\n",
            "  deploy-nico-microk8s-cached:\n    - build-nico-images\n    - checkout-nico-source\n",
            1,
        )
        with self.assertRaisesRegex(ValueError, "must not build images"):
            validate_repeat_deployment_contract(name, source, "nico-host-1")

    def test_rejects_retired_core_image_alias(self) -> None:
        repo_root = Path(__file__).resolve().parents[5]
        name = "dante-deploy-nico-microk8s.yaml"
        source = (repo_root / "docs/examples/dsx" / name).read_text()
        source = source.replace(
            "      global.image.repository: nico-host-1:5000/nico/nico",
            "      global.image.repository: nico-host-1:5000/nico/nvmetal-carbide",
            1,
        )

        with self.assertRaisesRegex(ValueError, "retired NICo Core image settings"):
            validate_core_image_contract(name, source, "nico-host-1")

    def test_rejects_missing_canonical_core_image_validation(self) -> None:
        repo_root = Path(__file__).resolve().parents[5]
        name = "dante-deploy-nico-microk8s.yaml"
        source = (repo_root / "docs/examples/dsx" / name).read_text()
        source = source.replace("          - nico/nico\n", "", 1)

        with self.assertRaisesRegex(ValueError, "missing canonical NICo Core image settings"):
            validate_core_image_contract(name, source, "nico-host-1")

    def test_rejects_missing_rms_opt_out(self) -> None:
        repo_root = Path(__file__).resolve().parents[5]
        name = "dante-deploy-nico-microk8s.yaml"
        source = (repo_root / "docs/examples/dsx" / name).read_text()
        source = source.replace('      NICO_SKIP_RMS: "true"\n', "", 1)

        with self.assertRaisesRegex(ValueError, "missing prerequisite opt-outs"):
            validate_prerequisite_opt_outs(name, source)


if __name__ == "__main__":
    unittest.main()
