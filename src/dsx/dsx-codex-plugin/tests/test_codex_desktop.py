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

    def test_context_update_preserves_instance_and_is_idempotent(self):
        self.assertEqual(self.create("qwen", "--no-auth"), 0)
        root = self.state / "qwen"
        config = root / "codex/config.toml"
        extra = ('\n[plugins.example]\nenabled = true\n'
                 '[projects.demo]\nmodel_context_window = 32768\n')
        config.write_text(config.read_text().replace('model_context_window = 32768\n',
                                                    'model_context_window = 32768 # budget\n') + extra)
        model_path = root / "codex/models.json"
        models = json.loads(model_path.read_text())
        models["models"].append({"slug": "another/model", "context_window": 32768})
        model_path.write_text(json.dumps(models))
        paths = [config, model_path, root / "backend.json"]
        original = {p.relative_to(root): p.read_bytes() for p in paths}
        task = root / "codex/sessions/existing.txt"
        task.parent.mkdir()
        task.write_text("preserve task history")
        args = ["custom", "qwen", "--state-dir", str(self.state),
                "--context-window", "65536", "--prepare-only"]
        self.assertEqual(self.invoke(*args), 0)
        self.assertIn("model_context_window = 65536 # budget\n", config.read_text())
        self.assertTrue(config.read_text().endswith(extra))
        settings = json.loads((root / "backend.json").read_text())
        self.assertEqual(settings, dict(json.loads(original[Path("backend.json")]), context_window=65536))
        models["models"][0]["context_window"] = 65536
        self.assertEqual(json.loads(model_path.read_text()), models)
        backups = list(root.glob("before-context-update-*"))
        self.assertEqual(len(backups), 1)
        for relative, content in original.items():
            self.assertEqual((backups[0] / relative).read_bytes(), content)
        updated = {p: p.read_bytes() for p in paths}
        self.assertEqual(self.invoke(*args), 0)
        self.assertEqual({p: p.read_bytes() for p in paths}, updated)
        self.assertEqual(list(root.glob("before-context-update-*")), backups)
        self.assertEqual(task.read_text(), "preserve task history")
        self.assertEqual(self.normal.read_text(), self.original)

    def test_context_update_rejects_invalid_or_inconsistent_settings_before_writing(self):
        for case in ("invalid", "config", "catalog"):
            with self.subTest(case=case):
                self.assertEqual(self.create(case, "--no-auth"), 0)
                root = self.state / case
                if case == "config":
                    path = root / "codex/config.toml"
                    path.write_text(path.read_text().replace("model_context_window = 32768",
                                                            "model_context_window = 16384"))
                elif case == "catalog":
                    path = root / "codex/models.json"
                    path.write_text(path.read_text().replace('"context_window": 32768',
                                                            '"context_window": 16384'))
                before = {p: p.read_bytes() for p in root.rglob("*") if p.is_file()}
                self.assertEqual(self.invoke("custom", case, "--state-dir", str(self.state),
                                             "--context-window", "4095" if case == "invalid" else "65536",
                                             "--prepare-only"), 1)
                self.assertEqual({p: p.read_bytes() for p in root.rglob("*") if p.is_file()}, before)
                self.assertFalse(list(root.glob("before-context-update-*")))

    def test_context_update_restores_original_files_after_write_failure(self):
        self.assertEqual(self.create("rollback", "--no-auth"), 0)
        root = self.state / "rollback"
        paths = [root / "codex/config.toml", root / "codex/models.json", root / "backend.json"]
        original = {p: p.read_bytes() for p in paths}
        write = desktop.private_write
        failed = False

        def fail_once(path, content):
            nonlocal failed
            if path == root / "codex/models.json" and not failed:
                failed = True
                raise OSError("Simulated disk write failure")
            write(path, content)

        with patch.object(desktop, "private_write", side_effect=fail_once):
            self.assertEqual(self.invoke("custom", "rollback", "--state-dir", str(self.state),
                                         "--context-window", "65536", "--prepare-only"), 1)
        self.assertTrue(failed)
        self.assertEqual({p: p.read_bytes() for p in paths}, original)

    def test_nemotron_uses_super_v3_and_one_million_token_budget(self):
        (self.home / ".bashrc").write_text("export OPENAI_API_KEY=fixture-key\n")
        self.assertEqual(self.invoke("nemotron", "--state-dir", str(self.state),
                                     "--prepare-only"), 0)
        root = self.state / "nemotron"
        self.assertEqual(json.loads((root / "backend.json").read_text())["context_window"], 1048576)
        model = json.loads((root / "codex/models.json").read_text())["models"][0]
        self.assertEqual(model["slug"], "nvidia/nvidia/nemotron-3-super-v3")
        self.assertEqual(model["display_name"], "Nemotron 3 Super v3 (NVIDIA)")
        self.assertEqual(model["context_window"], 1048576)
        self.assertIn("model_context_window = 1048576", (root / "codex/config.toml").read_text())

    def legacy_instance(self):
        self.assertEqual(self.invoke(
            "custom", "nemotron", "--state-dir", str(self.state), "--prepare-only",
            "--base-url", "https://inference-api.nvidia.com/v1", "--no-auth",
            "--model", "nvidia/nvidia/nemotron-3.5-lightning",
            "--display-name", "Nemotron 3.5 Lightning (NVIDIA)", "--context-window", "65536",
        ), 0)
        return self.state / "nemotron"

    def test_upgrade_preserves_settings_and_backs_up_then_is_idempotent(self):
        root = self.legacy_instance()
        config = root / "codex/config.toml"
        extra = '\n[plugins.example]\nenabled = true\n[projects.demo]\nmodel = "unrelated"\n'
        config.write_text(config.read_text() + extra)
        old_config = config.read_bytes()
        task = root / "codex/sessions/existing.txt"
        task.parent.mkdir()
        task.write_text("preserve task history")
        args = ["nemotron", "--state-dir", str(self.state), "--update-preset", "--prepare-only"]
        self.assertEqual(self.invoke(*args), 0)
        self.assertTrue(config.read_text().endswith(extra))
        settings = json.loads((root / "backend.json").read_text())
        self.assertEqual(settings["model"], "nvidia/nvidia/nemotron-3-super-v3")
        self.assertEqual(settings["context_window"], 65536)
        model = json.loads((root / "codex/models.json").read_text())["models"][0]
        self.assertEqual(model["slug"], settings["model"])
        self.assertEqual(model["context_window"], 65536)
        backups = list(root.glob("before-model-update-*"))
        self.assertEqual(len(backups), 1)
        self.assertEqual((backups[0] / "codex/config.toml").read_bytes(), old_config)
        self.assertEqual(self.invoke(*args), 0)
        self.assertEqual(list(root.glob("before-model-update-*")), backups)
        self.assertEqual(task.read_text(), "preserve task history")
        self.assertEqual(self.normal.read_text(), self.original)

    def test_upgrade_rejects_edited_model_before_any_write(self):
        root = self.legacy_instance()
        config = root / "codex/config.toml"
        config.write_text(config.read_text().replace('model = "nvidia/nvidia/nemotron-3.5-lightning"',
                                                    'model = "manually-selected"'))
        before = {p: p.read_bytes() for p in root.rglob("*") if p.is_file()}
        self.assertEqual(self.invoke("nemotron", "--state-dir", str(self.state),
                                     "--update-preset", "--prepare-only"), 1)
        self.assertEqual({p: p.read_bytes() for p in root.rglob("*") if p.is_file()}, before)

    def test_existing_instance_is_not_migrated_without_flag(self):
        root = self.legacy_instance()
        original = (root / "codex/config.toml").read_bytes()
        self.assertEqual(self.invoke("nemotron", "--state-dir", str(self.state), "--prepare-only"), 0)
        self.assertEqual((root / "codex/config.toml").read_bytes(), original)

    def test_nemotron_disables_overlapping_plugin_and_backs_up(self):
        root = self.legacy_instance()
        config = root / "codex/config.toml"
        extra = ('\n[plugins."unified-computer-use@openai-bundled"]\nenabled = true\n'
                 '\n[mcp_servers.node_repl]\ncommand = "/app/cua_node/bin/node_repl"\nargs = []\n'
                 '\n[mcp_servers.node_repl.env]\nEXAMPLE = "preserved"\n'
                 '\n[projects.demo]\nmodel = "unrelated"\n')
        for enabled in ("", "enabled = true # legacy\n"):
            with self.subTest(enabled=enabled):
                original = desktop.configuration(json.loads((root / "backend.json").read_text()),
                                                 root / "codex/models.json") + extra.replace(
                                                     "[mcp_servers.node_repl]\n", "[mcp_servers.node_repl]\n" + enabled)
                config.write_text(original)
                args = ["nemotron", "--state-dir", str(self.state), "--prepare-only"]
                self.assertEqual(self.invoke(*args), 0)
                expected = original.replace('[plugins."unified-computer-use@openai-bundled"]\nenabled = true',
                                            '[plugins."unified-computer-use@openai-bundled"]\nenabled = false')
                self.assertEqual(config.read_text(), expected)
                backups = list(root.glob("before-tool-repair-*"))
                self.assertTrue(any((p / "config.toml").read_text() == original for p in backups))
                self.assertEqual(self.invoke(*args), 0)
                self.assertEqual(config.read_text(), expected)
                self.assertEqual(list(root.glob("before-tool-repair-*")), backups)
        self.assertEqual(self.normal.read_text(), self.original)

    def test_nemotron_keeps_legacy_repl_without_enabled_replacement(self):
        root = self.legacy_instance()
        config = root / "codex/config.toml"
        base = config.read_text()
        legacy = '\n[mcp_servers.node_repl]\ncommand = "/app/cua_node/bin/node_repl"\n'
        for plugin in ("", '\n[plugins."unified-computer-use@openai-bundled"]\nenabled = false\n'):
            original = base + plugin + legacy
            config.write_text(original)
            self.assertEqual(self.invoke("nemotron", "--state-dir", str(self.state), "--prepare-only"), 0)
            self.assertEqual(config.read_text(), original)
        self.assertFalse(list(root.glob("before-tool-repair-*")))

    def test_nemotron_preserves_user_defined_node_repl(self):
        root = self.legacy_instance()
        config = root / "codex/config.toml"
        original = config.read_text() + ('\n[plugins."unified-computer-use@openai-bundled"]\nenabled = true\n'
                                       '\n[mcp_servers.node_repl]\ncommand = "/my/custom/server"\n')
        config.write_text(original)
        self.assertEqual(self.invoke("nemotron", "--state-dir", str(self.state), "--prepare-only"), 0)
        self.assertEqual(config.read_text(), original)
        self.assertFalse(list(root.glob("before-tool-repair-*")))

    def test_nemotron_keeps_unified_plugin_when_legacy_server_is_disabled(self):
        root = self.legacy_instance()
        config = root / "codex/config.toml"
        original = config.read_text() + ('\n[plugins."unified-computer-use@openai-bundled"]\nenabled = true\n'
                                       '\n[mcp_servers.node_repl]\nenabled = false\n'
                                       'command = "/app/cua_node/bin/node_repl"\n')
        config.write_text(original)
        self.assertEqual(self.invoke("nemotron", "--state-dir", str(self.state), "--prepare-only"), 0)
        self.assertEqual(config.read_text(), original)
        self.assertFalse(list(root.glob("before-tool-repair-*")))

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
