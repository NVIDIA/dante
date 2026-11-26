# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Check private lab credential initialization and operator overrides."""
import os
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

from generate_workspace import LAB_CREDENTIALS, write_workspace_env


class WorkspaceCredentialTests(unittest.TestCase):
    def setUp(self):
        self.directory = tempfile.TemporaryDirectory()
        self.addCleanup(self.directory.cleanup)
        self.output = Path(self.directory.name)
        self.env = self.output / ".env"
        self.environment = patch.dict(os.environ, {}, clear=True)
        self.environment.start()
        self.addCleanup(self.environment.stop)

    def test_fresh_lab_is_ready_without_manual_credential_edit(self):
        write_workspace_env(self.output)
        values = dict(line.split("=", 1) for line in self.env.read_text().splitlines())
        for name, value in LAB_CREDENTIALS.items():
            self.assertEqual(values[name], value)
        self.assertEqual(self.env.stat().st_mode & 0o777, 0o600)

    def test_environment_overrides_defaults_as_literal_docker_values(self):
        with patch.dict(os.environ, {"NICO_DEV_CLIENT_SECRET": "custom-$value='literal'"}):
            write_workspace_env(self.output)
        self.assertIn("NICO_DEV_CLIENT_SECRET=custom-$value='literal'\n", self.env.read_text())

    def test_regeneration_preserves_nonempty_existing_credentials(self):
        original = "# retained\nSSH_USER=chosen\nNICO_DEV_CLIENT_SECRET=rotated\nNICO_DEV_ADMIN_PASSWORD=operator-selected\n"
        self.env.write_text(original)
        with patch.dict(os.environ, {"NICO_DEV_CLIENT_SECRET": "different"}):
            write_workspace_env(self.output)
        self.assertEqual(self.env.read_text(), original)
        self.assertEqual(self.env.stat().st_mode & 0o777, 0o600)

    def test_refresh_fills_old_empty_slots_and_missing_settings(self):
        self.env.write_text("SSH_USER=chosen\nNICO_DEV_CLIENT_SECRET=\n")
        write_workspace_env(self.output)
        self.assertTrue(self.env.read_text().startswith("SSH_USER=chosen\n"))
        for name, value in LAB_CREDENTIALS.items():
            self.assertIn(name + "=" + value + "\n", self.env.read_text())

    def test_rejects_newline_injection_without_replacing_existing_file(self):
        self.env.write_text("SSH_USER=chosen\n")
        with patch.dict(os.environ, {"NICO_DEV_CLIENT_SECRET": "invalid\nOTHER=injected"}):
            with self.assertRaisesRegex(ValueError, "single-line"):
                write_workspace_env(self.output)
        self.assertEqual(self.env.read_text(), "SSH_USER=chosen\n")

    def test_rejects_symlink_without_changing_target(self):
        target = self.output / "elsewhere"
        target.write_text("retain\n")
        self.env.symlink_to(target)
        with self.assertRaisesRegex(ValueError, "symlinked"):
            write_workspace_env(self.output)
        self.assertEqual(target.read_text(), "retain\n")

    def test_rejects_ambiguous_duplicate_settings(self):
        self.env.write_text("NICO_DEV_CLIENT_SECRET=first\nNICO_DEV_CLIENT_SECRET=second\n")
        with self.assertRaisesRegex(ValueError, "duplicate"):
            write_workspace_env(self.output)


if __name__ == "__main__":
    unittest.main()
