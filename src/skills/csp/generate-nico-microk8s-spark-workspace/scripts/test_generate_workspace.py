#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

import tempfile
import unittest
from pathlib import Path

from generate_workspace import WORKFLOW_FILES, default_output, generate_workspace, workspace_slug


class GenerateWorkspaceTest(unittest.TestCase):
    def test_renders_workspace_container_name_and_visualizer_port(self) -> None:
        repo_root = Path(__file__).resolve().parents[5]
        with tempfile.TemporaryDirectory() as temp_dir:
            output = Path(temp_dir) / "nico_workspace_spark2"
            generate_workspace(
                repo_root=repo_root,
                output=output,
                workspace_name="spark2",
                visualizer_port=8889,
                force=False,
            )

            readme = (output / "README.md").read_text()
            self.assertEqual(readme.count("--name dante-local-run-spark2 \\"), 3)
            self.assertNotIn("--name dante-local-run \\", readme)
            self.assertEqual(readme.count("127.0.0.1:8889:8889"), 3)
            self.assertNotIn("127.0.0.1:8888", readme)
            self.assertIn("--workspace-name spark2", readme)
            self.assertIn("--visualizer-port 8889", readme)

            for name in WORKFLOW_FILES:
                workflow = (output / name).read_text()
                self.assertIn("  block_on_exit: always", workflow)
                self.assertIn("    port: 8889", workflow)
                self.assertIn("    include_system_artifacts: true", workflow)
                self.assertRegex(workflow, r"(?m)^  analyze-nico-run:\n    run_when: always$")

            self.assertEqual((output / ".env").read_text(), "SSH_USER=\nSSH_PASSWORD=\n")
            self.assertEqual((output / ".env").stat().st_mode & 0o777, 0o600)

    def test_normalizes_workspace_name_for_docker(self) -> None:
        self.assertEqual(workspace_slug(" Spark 2 "), "spark-2")
        self.assertEqual(default_output("spark2"), Path.home() / "nico_workspace_spark2")


if __name__ == "__main__":
    unittest.main()
