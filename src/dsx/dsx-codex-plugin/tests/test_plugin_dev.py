# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Tests for local plugin refresh, stale bundle detection, and mutation ordering."""

import argparse
from contextlib import redirect_stdout
import importlib.util
import io
import json
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest
from unittest import mock


SPEC = importlib.util.spec_from_file_location(
    "plugin_dev", Path(__file__).resolve().parents[1] / "scripts" / "plugin_dev.py",
)
plugin_dev = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(plugin_dev)


class MonorepoTests(unittest.TestCase):
    def test_working_tree_reports_only_plugin_edits(self):
        with tempfile.TemporaryDirectory() as directory:
            repository = Path(directory)
            subprocess.run(["git", "init", "--quiet", str(repository)], check=True)
            root = repository / "src/dsx/dsx-codex-plugin"
            root.mkdir(parents=True)
            (root / "README.md").write_text("Plugin edit\n")
            (repository / "unrelated.txt").write_text("Unrelated edit\n")
            args = argparse.Namespace(codex_home=repository / "codex",
                                      plugin_creator_root=None, skill_creator_root=None)
            dev = plugin_dev.PluginDev(root, args)
            output = io.StringIO()
            with redirect_stdout(output):
                dev.working_tree()
            self.assertIn("1 uncommitted paths", output.getvalue())
            self.assertNotIn("2 uncommitted paths", output.getvalue())


class PluginDevTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.base = Path(self.temp.name)
        self.root = self.base / "dsx-codex-plugin"
        self.root.mkdir()
        self.codex_home = self.base / "codex"
        self.manifest = self.root / ".codex-plugin" / "plugin.json"
        self.manifest.parent.mkdir()
        self.manifest.write_text(json.dumps({"name": "dsx-codex-plugin", "version": "0.1.0+codex.old"}))
        self.skill = self.root / "skills" / "nico" / "SKILL.md"
        self.skill.parent.mkdir(parents=True)
        self.skill.write_text("---\nname: nico\ndescription: Read NICo state.\n---\nInstructions.\n")
        self.plugin_creator = self.base / "plugin-creator"
        self.skill_creator = self.base / "skill-creator"
        for directory, names in (
            (self.plugin_creator, ("read_marketplace_name.py", "validate_plugin.py", "update_plugin_cachebuster.py")),
            (self.skill_creator, ("quick_validate.py",)),
        ):
            (directory / "scripts").mkdir(parents=True)
            for name in names:
                (directory / "scripts" / name).touch()
        self.args = argparse.Namespace(
            command="reload", no_bump=False, marketplace_path=None,
            codex_home=self.codex_home, plugin_creator_root=self.plugin_creator,
            skill_creator_root=self.skill_creator, codex="codex",
        )
        self.entry = {
            "name": "dsx-codex-plugin", "marketplaceName": "personal",
            "version": "0.1.0+codex.old", "enabled": True,
            "source": {"source": "local", "path": str(self.root)},
        }
        self.dev = plugin_dev.PluginDev(self.root, self.args)
        self.calls = []
        self.bump_versions = ["0.1.0+codex.fresh"]
        self.validation_error = None
        self.install_error = None
        self.git_status = ""
        self.available_only = False
        self.output = io.StringIO()
        output_patch = redirect_stdout(self.output)
        output_patch.__enter__()
        self.addCleanup(output_patch.__exit__, None, None, None)
        runner_patch = mock.patch.object(plugin_dev, "run", side_effect=self.fake_run)
        runner_patch.start()
        self.addCleanup(runner_patch.stop)
        self.copy_install()

    def cache(self, version=None):
        return self.codex_home / "plugins" / "cache" / "personal" / "dsx-codex-plugin" / (version or self.entry["version"])

    def copy_install(self):
        self.entry["version"] = json.loads(self.manifest.read_text())["version"]
        shutil.copytree(self.root, self.cache(), dirs_exist_ok=True, ignore=shutil.ignore_patterns(".git", "__pycache__", "*.pyc"))

    def fake_run(self, command, cwd):
        self.calls.append(command)
        if command[:3] == ["git", "status", "--short"]:
            return self.git_status
        if command[:3] == ["codex", "plugin", "list"]:
            return json.dumps({
                "installed": [] if self.available_only else [self.entry],
                "available": [self.entry] if self.available_only else [],
            })
        if command[:3] == ["codex", "plugin", "add"]:
            if self.install_error:
                raise plugin_dev.DevError(self.install_error)
            self.copy_install()
            self.available_only = False
            return "{}"
        helper = Path(command[1]).name
        if helper == "read_marketplace_name.py":
            return "personal"
        if helper in {"validate_plugin.py", "quick_validate.py"}:
            if self.validation_error == helper:
                raise plugin_dev.DevError(f"{helper} failed validation")
            return "valid"
        if helper == "update_plugin_cachebuster.py":
            manifest = json.loads(self.manifest.read_text())
            manifest["version"] = self.bump_versions.pop(0)
            self.manifest.write_text(json.dumps(manifest))
            return "updated"
        self.fail(f"Unexpected command: {command}")

    def mutation_calls(self):
        return [call for call in self.calls if "update_plugin_cachebuster.py" in " ".join(call)
                or call[:3] == ["codex", "plugin", "add"]]

    def test_reload_replaces_renamed_and_deleted_skills(self):
        obsolete = self.root / "skills" / "obsolete" / "SKILL.md"
        obsolete.parent.mkdir()
        obsolete.write_text("---\nname: obsolete\ndescription: Obsolete.\n---\n")
        self.copy_install()
        shutil.rmtree(obsolete.parent)
        renamed = self.root / "skills" / "nico-health"
        self.skill.parent.rename(renamed)
        (renamed / "SKILL.md").write_text("---\nname: nico-health\ndescription: Read health.\n---\n")
        self.dev.execute()
        self.assertEqual("0.1.0+codex.fresh", self.entry["version"])
        self.assertTrue((self.cache() / "skills" / "nico-health" / "SKILL.md").is_file())
        self.assertFalse((self.cache() / "skills" / "nico").exists())
        self.assertFalse((self.cache() / "skills" / "obsolete").exists())
        self.assertIn("Desktop discovery is separate", self.output.getvalue())
        self.assertIn("Force reload skills", self.output.getvalue())

    def test_check_detects_version_mismatch_without_mutating(self):
        self.args.command = "check"
        self.entry["version"] = "0.1.0+codex.stale"
        with self.assertRaisesRegex(plugin_dev.DevError, "Installed version.*differs"):
            self.dev.execute()
        self.assertEqual([], self.mutation_calls())

    def test_check_detects_same_version_stale_content(self):
        self.args.command = "check"
        self.skill.write_text(self.skill.read_text() + "New behavior.\n")
        with self.assertRaisesRegex(plugin_dev.DevError, "changed: skills/nico/SKILL.md"):
            self.dev.execute()
        self.assertEqual([], self.mutation_calls())

    def test_check_detects_missing_and_extra_paths_after_rename(self):
        self.args.command = "check"
        self.skill.parent.rename(self.root / "skills" / "nico-new")
        with self.assertRaises(plugin_dev.DevError) as raised:
            self.dev.execute()
        self.assertIn("missing: skills/nico-new/SKILL.md", str(raised.exception))
        self.assertIn("extra: skills/nico/SKILL.md", str(raised.exception))

    def test_check_detects_removed_extra_non_skill_file(self):
        self.args.command = "check"
        (self.cache() / "old-reference.md").write_text("removed")
        with self.assertRaisesRegex(plugin_dev.DevError, "extra: old-reference.md"):
            self.dev.execute()

    def test_check_requires_cache_and_enabled_plugin(self):
        self.args.command = "check"
        self.entry["enabled"] = False
        with self.assertRaisesRegex(plugin_dev.DevError, "disabled"):
            self.dev.execute()
        self.entry["enabled"] = True
        shutil.rmtree(self.cache())
        with self.assertRaisesRegex(plugin_dev.DevError, "cache is missing"):
            self.dev.execute()

    def test_wrong_marketplace_source_prevents_mutation(self):
        self.entry["source"]["path"] = str(self.base / "other-checkout")
        with self.assertRaisesRegex(plugin_dev.DevError, "not this checkout"):
            self.dev.execute()
        self.assertEqual([], self.mutation_calls())

    def test_relative_or_remote_marketplace_source_is_rejected(self):
        for source in ({"source": "local", "path": "./plugins/dsx-codex-plugin"},
                       {"source": "git", "path": str(self.root)}):
            self.entry["source"] = source
            with self.assertRaisesRegex(plugin_dev.DevError, "absolute local source"):
                self.dev.execute()
        self.assertEqual([], self.mutation_calls())

    def test_marketplace_source_symlink_resolves_to_checkout(self):
        self.args.command = "check"
        link = self.base / "marketplace-source"
        link.symlink_to(self.root, target_is_directory=True)
        self.entry["source"]["path"] = str(link)
        self.dev.execute()
        self.assertIn("files match", self.output.getvalue())

    def test_validation_failure_prevents_cachebuster_and_install(self):
        before = self.manifest.read_bytes()
        for helper in ("validate_plugin.py", "quick_validate.py"):
            self.validation_error = helper
            with self.assertRaisesRegex(plugin_dev.DevError, "failed validation"):
                self.dev.execute()
            self.assertEqual(before, self.manifest.read_bytes())
            self.assertEqual([], self.mutation_calls())

    def test_directory_symlink_cannot_be_silently_omitted_from_verification(self):
        external = self.base / "external"
        external.mkdir()
        (external / "instructions.md").write_text("Additional plugin instructions")
        (self.root / "linked-files").symlink_to(external, target_is_directory=True)
        with self.assertRaisesRegex(plugin_dev.DevError, "Cannot verify directory symlink"):
            self.dev.execute()
        self.assertEqual([], self.mutation_calls())

    def test_skill_name_mismatch_prevents_mutation(self):
        self.skill.write_text("---\nname: old-name\ndescription: Read state.\n---\n")
        with self.assertRaisesRegex(plugin_dev.DevError, "does not match directory"):
            self.dev.execute()
        self.assertEqual([], self.mutation_calls())

    def test_install_failure_propagates_and_does_not_claim_verification(self):
        self.install_error = "codex plugin add failed: disk full"
        with self.assertRaisesRegex(plugin_dev.DevError, "disk full"):
            self.dev.execute()
        self.assertNotIn("Verified", self.output.getvalue())

    def test_timestamp_collision_waits_and_uses_default_helper_again(self):
        self.bump_versions = [self.entry["version"], "0.1.0+codex.fresh"]
        with mock.patch.object(plugin_dev.time, "sleep") as sleep:
            self.dev.execute()
        sleep.assert_called_once_with(1.05)
        bumps = [call for call in self.mutation_calls() if "update_plugin_cachebuster.py" in " ".join(call)]
        self.assertEqual(2, len(bumps))
        self.assertTrue(all(len(call) == 3 for call in bumps))

    def test_timestamp_collision_with_old_cache_is_also_avoided(self):
        occupied = "0.1.0+codex.occupied"
        self.cache(occupied).mkdir(parents=True)
        self.bump_versions = [occupied, "0.1.0+codex.fresh"]
        with mock.patch.object(plugin_dev.time, "sleep") as sleep:
            self.dev.execute()
        sleep.assert_called_once()
        self.assertEqual("0.1.0+codex.fresh", self.entry["version"])

    def test_repeated_collision_is_bounded_and_prevents_install(self):
        self.bump_versions = [self.entry["version"]] * 3
        with mock.patch.object(plugin_dev.time, "sleep") as sleep:
            with self.assertRaisesRegex(plugin_dev.DevError, "after three attempts"):
                self.dev.execute()
        self.assertEqual(2, sleep.call_count)
        self.assertFalse(any(call[:3] == ["codex", "plugin", "add"] for call in self.calls))

    def test_prepare_stops_before_install_and_no_bump_reload_preserves_version(self):
        self.args.command = "prepare"
        self.dev.execute()
        self.assertEqual("0.1.0+codex.old", self.entry["version"])
        self.assertEqual(1, len(self.mutation_calls()))
        self.calls.clear()
        self.args.command = "reload"
        self.args.no_bump = True
        self.dev.execute()
        self.assertEqual([["codex", "plugin", "add", "dsx-codex-plugin@personal", "--json"]], self.mutation_calls())
        self.assertTrue(any("quick_validate.py" in " ".join(call) for call in self.calls))
        self.assertEqual("0.1.0+codex.fresh", self.entry["version"])

    def test_reload_can_install_available_local_plugin(self):
        self.available_only = True
        self.dev.execute()
        self.assertFalse(self.available_only)

    def test_working_tree_edits_disclosed_and_local_noise_ignored(self):
        self.args.command = "check"
        self.git_status = " M skills/nico/SKILL.md\n?? notes.txt"
        (self.root / ".git").mkdir()
        (self.root / ".git" / "config").write_text("local config")
        (self.root / "__pycache__").mkdir()
        (self.root / "__pycache__" / "cache.pyc").write_bytes(b"bytecode")
        (self.cache() / "stale.pyc").write_bytes(b"bytecode")
        self.dev.execute()
        self.assertIn("2 uncommitted paths", self.output.getvalue())
        self.assertIn("reload packages these plugin edits", self.output.getvalue())


class CommandTests(unittest.TestCase):
    def test_cli_and_cache_use_same_codex_home_environment(self):
        with mock.patch.dict(plugin_dev.os.environ, {"CODEX_HOME": "/tmp/plugin-dev-test-home"}):
            with mock.patch.object(plugin_dev, "PluginDev") as workflow:
                self.assertEqual(0, plugin_dev.main(["check"]))
        self.assertEqual(Path("/tmp/plugin-dev-test-home"), workflow.call_args.args[1].codex_home)

    def test_nonzero_subprocess_exit_surfaces_stderr(self):
        result = subprocess.CompletedProcess(["codex"], 17, stdout="", stderr="install denied")
        with mock.patch.object(plugin_dev.subprocess, "run", return_value=result) as command:
            with self.assertRaisesRegex(plugin_dev.DevError, r"failed \(17\): install denied"):
                plugin_dev.run(["codex", "plugin", "add", "p@m"], Path.cwd())
        self.assertEqual(120, command.call_args.kwargs["timeout"])
        self.assertNotIn("shell", command.call_args.kwargs)

    def test_command_timeout_becomes_actionable_error(self):
        with mock.patch.object(plugin_dev.subprocess, "run", side_effect=subprocess.TimeoutExpired("codex", 120)):
            with self.assertRaisesRegex(plugin_dev.DevError, "Could not run codex"):
                plugin_dev.run(["codex"], Path.cwd())


if __name__ == "__main__":
    unittest.main()
