# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Check independent desktop homes and credential handling without inference."""

import contextlib
import importlib.util
import io
import json
import os
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import patch

SCRIPT = Path(__file__).resolve().parents[1] / "scripts/codex_desktop.py"
spec = importlib.util.spec_from_file_location("codex_desktop", SCRIPT)
desktop = importlib.util.module_from_spec(spec)
spec.loader.exec_module(desktop)


class DesktopTests(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory()
        self.addCleanup(self.temporary.cleanup)
        self.home = Path(self.temporary.name)
        self.state = self.home / "instances"
        self.normal = self.home / ".codex/config.toml"
        self.normal.parent.mkdir()
        self.original = 'model = "gpt-6-astra"\n# preserve user settings\n'
        self.normal.write_text(self.original)
        self.home_patch = patch.object(Path, "home", return_value=self.home)
        self.home_patch.start()
        self.addCleanup(self.home_patch.stop)

    def invoke(self, *arguments):
        with contextlib.redirect_stdout(io.StringIO()), contextlib.redirect_stderr(io.StringIO()):
            return desktop.main(list(arguments))

    def create(self, name="demo", *options):
        return self.invoke("custom", name, "--state-dir", str(self.state), "--prepare-only",
                           "--base-url", "https://example.com/v1", "--model", "company/model",
                           *options)

    def test_separate_instances_preserve_normal_and_saved_settings(self):
        self.assertEqual(self.create("one", "--no-auth"), 0)
        self.assertEqual(self.create("two", "--no-auth"), 0)
        config = self.state / "one/codex/config.toml"
        config.write_text(config.read_text() + '\n[plugins.example]\nenabled = true\n')
        expected = config.read_bytes()
        self.assertEqual(self.invoke("custom", "one", "--state-dir", str(self.state), "--prepare-only"), 0)
        self.assertEqual(config.read_bytes(), expected)
        self.assertEqual(self.normal.read_text(), self.original)
        for name in ("one", "two"):
            root = self.state / name
            command, env = desktop.launch_command(Path("/app"), root)
            self.assertEqual(env["CODEX_HOME"], str(root / "codex"))
            self.assertEqual(env["CODEX_ELECTRON_USER_DATA_PATH"], str(root / "app-data"))
            self.assertIn(f"--user-data-dir={root / 'app-data'}", command)
            self.assertEqual((root / "backend.json").stat().st_mode & 0o777, 0o600)

    def test_default_clears_custom_environment_and_does_not_write(self):
        with patch.dict(os.environ, {"CODEX_HOME": "/custom", "CODEX_PROFILE": "custom",
                                    "CODEX_ELECTRON_USER_DATA_PATH": "/custom-app"}):
            command, env = desktop.launch_command(Path("/app"), None)
        self.assertEqual(command, ["/app"])
        self.assertNotIn("CODEX_HOME", env)
        self.assertNotIn("CODEX_ELECTRON_USER_DATA_PATH", env)
        self.assertNotIn("CODEX_PROFILE", env)
        self.assertEqual(self.invoke("default", "--prepare-only"), 0)
        self.assertEqual(self.normal.read_text(), self.original)
        self.assertFalse(self.state.exists())

    def test_key_file_with_spaces_and_banners_outputs_only_credential(self):
        key_file = self.home / "key source 'quoted'.bash"
        value = "fixture-" + self.home.name
        key_file.write_text('[[ $- == *i* ]] || return\nprintf "startup banner\\n"\n'
                            + 'export DEMO_TEST_KEY=' + value + '\n')
        self.assertEqual(self.create("keyfile", "--key-file", str(key_file),
                                     "--env-key", "DEMO_TEST_KEY"), 0)
        command = desktop.key_command(str(key_file), "DEMO_TEST_KEY")
        result = subprocess.run(["/bin/bash", *command], capture_output=True, check=True)
        self.assertEqual(result.stdout.decode(), value)
        for path in (self.state / "keyfile").rglob("*"):
            if path.is_file():
                self.assertNotIn(value, path.read_text())

    def test_missing_key_fails_before_writing(self):
        with patch.dict(os.environ, {}, clear=True):
            self.assertEqual(self.create("missing"), 1)
        self.assertFalse(self.state.exists())

    def test_reconfiguration_requires_a_new_instance(self):
        self.assertEqual(self.create("existing", "--no-auth"), 0)
        config = self.state / "existing/codex/config.toml"
        old = config.read_bytes()
        self.assertEqual(self.create("existing", "--no-auth"), 1)
        self.assertEqual(old, config.read_bytes())

    def test_nemotron_uses_published_one_million_token_context(self):
        (self.home / ".bashrc").write_text("export OPENAI_API_KEY=fixture-key\n")
        self.assertEqual(self.invoke("nemotron", "--state-dir", str(self.state),
                                     "--prepare-only"), 0)
        root = self.state / "nemotron"
        self.assertEqual(json.loads((root / "backend.json").read_text())["context_window"], 1048576)
        model = json.loads((root / "codex/models.json").read_text())["models"][0]
        self.assertEqual(model["context_window"], 1048576)
        self.assertIn("model_context_window = 1048576", (root / "codex/config.toml").read_text())

    def test_invalid_names_and_api_routes_are_rejected(self):
        for name in ("../escape", "/absolute", "Upper", "a/b"):
            self.assertEqual(self.create(name, "--no-auth"), 1)
        for url in ("https://example.com/v1/chat/completions", "http://example.com/v1",
                    "https://user:password@example.com/v1", "https://example.com/v1?key=example"):
            self.assertEqual(self.invoke("custom", "bad", "--state-dir", str(self.state),
                                         "--prepare-only", "--base-url", url, "--model", "test",
                                         "--no-auth"), 1)
        self.assertFalse(self.state.exists())

    def test_macos_launch_explicitly_passes_both_directories(self):
        with patch.object(desktop.sys, "platform", "darwin"):
            command, _ = desktop.launch_command(Path("/Applications/Codex.app"), self.state / "mac")
        self.assertEqual(command[:2], ["/usr/bin/open", "-n"])
        self.assertIn(f"CODEX_HOME={self.state / 'mac/codex'}", command)
        self.assertIn(f"CODEX_ELECTRON_USER_DATA_PATH={self.state / 'mac/app-data'}", command)


if __name__ == "__main__":
    unittest.main()
