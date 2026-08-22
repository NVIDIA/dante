#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

import tempfile
import unittest
from pathlib import Path

from generate_workspace import (
    WORKFLOW_FILES,
    default_output,
    generate_workspace,
    render_workflow,
    resolve_git_sha,
    workspace_slug,
)


class GenerateWorkspaceTest(unittest.TestCase):
    def test_render_workflow_enforces_block_on_exit_always(self) -> None:
        repo_root = Path(__file__).resolve().parents[5]
        source = (repo_root / "docs/examples/dsx/dante-deploy-nico-microk8s-spark.yaml").read_text()
        source = source.replace("  block_on_exit: always", "  block_on_exit: never", 1)

        rendered = render_workflow(
            source,
            visualizer_port=8888,
            openapi_port=8091,
            kubernetes_proxy_port=18001,
            workspace_name="spark1",
            spark_host="spark-devtech1",
            remote_user="devtech1",
            repository="https://github.com/example/infra-controller.git",
            revision="dgx-spark-arm64",
            git_sha="10194c3fd71b94d77edf5053fdaa8dcadb2fbdda",
        )

        self.assertEqual(rendered.count("  block_on_exit: always"), 1)
        self.assertNotIn("  block_on_exit: never", rendered)

    def test_render_workflow_bounds_diagnostic_logs(self) -> None:
        repo_root = Path(__file__).resolve().parents[5]
        source = (repo_root / "docs/examples/dsx/dante-deploy-nico-microk8s-spark.yaml").read_text()
        source = source.replace("    tail_lines: 200", "    tail_lines: -1", 1)
        source = source.replace("    follow_seconds: 0", "    follow_seconds: 30", 1)

        rendered = render_workflow(
            source,
            visualizer_port=8888,
            openapi_port=8091,
            kubernetes_proxy_port=18001,
            workspace_name="spark1",
            spark_host="spark-devtech1",
            remote_user="devtech1",
            repository="https://github.com/example/infra-controller.git",
            revision="dgx-spark-arm64",
            git_sha="10194c3fd71b94d77edf5053fdaa8dcadb2fbdda",
        )

        self.assertIn("    tail_lines: 200\n", rendered)
        self.assertIn("    follow_seconds: 0\n", rendered)
        self.assertNotIn("    tail_lines: -1\n", rendered)
        self.assertNotIn("    follow_seconds: 30\n", rendered)

    def test_renders_workspace_container_name_and_service_ports(self) -> None:
        repo_root = Path(__file__).resolve().parents[5]
        with tempfile.TemporaryDirectory() as temp_dir:
            output = Path(temp_dir) / "nico_workspace_spark2"
            generate_workspace(
                repo_root=repo_root,
                output=output,
                workspace_name="spark2",
                visualizer_port=8889,
                openapi_port=8092,
                kubernetes_proxy_port=18002,
                force=False,
                spark_host="spark-devtech2",
                remote_user="devtech2",
                repository="https://github.com/example/infra-controller.git",
                revision="dgx-spark-arm64",
                git_sha="10194c3fd71b94d77edf5053fdaa8dcadb2fbdda",
            )

            readme = (output / "README.md").read_text()
            self.assertEqual(readme.count("--name dante-local-run-spark2 \\"), 6)
            self.assertNotIn("--name dante-local-run \\", readme)
            self.assertNotIn("DANTE_GLOBAL_BLOCKONEXIT", readme)
            self.assertEqual(readme.count("127.0.0.1:8889:8889"), 6)
            self.assertNotIn("127.0.0.1:8888", readme)
            self.assertNotIn("127.0.0.1:8092:8092", readme)
            self.assertIn("http://127.0.0.1:8889/proxy/nico-openapi/", readme)
            self.assertIn("--workflow destroy-nico-openapi-only", readme)
            self.assertIn("/proxy/nico-rest/", readme)
            self.assertIn("/proxy/nico-temporal/", readme)
            self.assertIn("/proxy/nico-keycloak/", readme)
            self.assertIn("--workspace-name spark2", readme)
            self.assertIn("--visualizer-port 8889", readme)
            self.assertIn("--openapi-port 8092", readme)
            self.assertIn("--kubernetes-proxy-port 18002", readme)
            self.assertIn("--spark-host spark-devtech2", readme)
            self.assertIn("--remote-user devtech2", readme)
            self.assertIn("--workflow populate-mock-aifactory-data", readme)
            self.assertIn("nico/machine-a-tron", readme)
            self.assertIn("fixed platform `linux/amd64`", readme)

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

            deploy = (output / "dante-deploy-nico-microk8s-spark.yaml").read_text()
            self.assertRegex(deploy, r"(?m)^  diagnose-nico:\n    run_when: always$")
            self.assertRegex(deploy, r"(?m)^  validate-nico:\n    run_when: always$")
            self.assertIn("    api_validation_mode: lifecycle", deploy)
            self.assertNotIn("validate-nico-api", deploy)
            self.assertNotIn("lifecycle_timeout_seconds:", deploy)
            self.assertNotIn("require_task_identifiers:", deploy)
            self.assertNotIn("    capabilities:\n", deploy)
            self.assertIn("diagnose-nico:\n    run_when: always\n    source_path: /home/devtech2/nico/infra-controller-fork-dante-lab", deploy)
            self.assertIn("container_name: dante-nico-openapi-spark2", deploy)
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
            self.assertIn("    - deploy-nico-rest\n    - deploy-nico-openapi\n    - deploy-nico-flow", deploy)
            self.assertIn("ip_address: spark-devtech2", deploy)
            self.assertIn("repository: https://github.com/example/infra-controller.git", deploy)
            self.assertIn("revision: dgx-spark-arm64", deploy)
            self.assertIn("kubeconfig_path: /home/devtech2/.kube/config", deploy)
            self.assertIn("tag: 10194c3fd71b94d77edf5053fdaa8dcadb2fbdda", deploy)
            self.assertIn("temporal_service_name: temporal-web\n    temporal_service_port: 8080", deploy)
            self.assertIn("keycloak_service_namespace: nico-rest", deploy)
            self.assertIn("  populate-mock-aifactory-data:\n    # This deploy-all template", deploy)
            self.assertIn("    confirm: true", deploy)
            self.assertIn("workflows:\n  populate-mock-aifactory-data:\n    - populate-mock-aifactory-data", deploy)
            self.assertIn(
                "    - deploy-nico-site-agent\n"
                "    - nico-add-machine-a-tron-instance\n"
                "    - populate-mock-aifactory-data\n"
                "    - diagnose-nico",
                deploy,
            )

            combined = (output / "dante-nico-microk8s-spark.yaml").read_text()
            for workflow in (deploy, combined):
                self.assertIn("    tail_lines: 200\n", workflow)
                self.assertIn("    follow_seconds: 0\n", workflow)
                self.assertIn("    create_core_alias: true\n    include_machine_a_tron: true", workflow)
                self.assertRegex(
                    workflow,
                    r"(?m)^  nico-add-machine-a-tron-instance:\n"
                    r"(?:    #.*\n)?    instances: 10\n"
                    r"    namespace: nico-mat$",
                )
                self.assertEqual(workflow.count("          - nico/machine-a-tron\n"), 1)
                self.assertIn("      - nico-mat\n", workflow)
                self.assertIn("      - name: nico-mat\n", workflow)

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
            self.assertIn(
                "    - deploy-nico-site-agent\n"
                "    - nico-add-machine-a-tron-instance\n"
                "    - populate-mock-aifactory-data\n"
                "    - diagnose-nico",
                combined,
            )
            self.assertIn("    - destroy-nico-core\n    - destroy-mock-aifactory-data\n    - destroy-nico-prerequisites", combined)

            destroy = (output / "dante-destroy-nico-microk8s-spark.yaml").read_text()
            self.assertIn("  destroy-nico-openapi:\n", destroy)
            for workflow in (destroy, combined):
                self.assertIn(
                    "  destroy-nico-machine-a-tron:\n"
                    "    run_when: always\n"
                    "    confirm: true\n"
                    "    source_path: /home/devtech2/nico/infra-controller-fork-dante-lab\n"
                    "    namespace: nico-mat\n"
                    "    delete_namespace: true\n"
                    "    wait_timeout_seconds: 300",
                    workflow,
                )
                self.assertIn(
                    "    - destroy-nico-openapi\n"
                    "    - destroy-nico-machine-a-tron\n"
                    "    - destroy-nico-site-agent",
                    workflow,
                )
            self.assertIn("    - destroy-nico-core\n    - destroy-mock-aifactory-data\n    - destroy-nico-prerequisites", destroy)
            self.assertNotIn("nico-add-machine-a-tron-instance", destroy)

            self.assertEqual((output / ".env").read_text(), "SSH_USER=\nSSH_PASSWORD=\n")
            self.assertEqual((output / ".env").stat().st_mode & 0o777, 0o600)

    def test_normalizes_workspace_name_for_docker(self) -> None:
        self.assertEqual(workspace_slug(" Spark 2 "), "spark-2")
        self.assertEqual(default_output("spark2"), Path.home() / "nico_workspace_spark2")

    def test_uses_full_revision_as_git_sha_without_remote_lookup(self) -> None:
        git_sha = "10194c3fd71b94d77edf5053fdaa8dcadb2fbdda"
        self.assertEqual(resolve_git_sha("https://example.invalid/repo.git", git_sha), git_sha)

    def test_rejects_incomplete_explicit_git_sha(self) -> None:
        with self.assertRaisesRegex(ValueError, "40-character"):
            resolve_git_sha("https://example.invalid/repo.git", "main", "10194c3")


if __name__ == "__main__":
    unittest.main()
