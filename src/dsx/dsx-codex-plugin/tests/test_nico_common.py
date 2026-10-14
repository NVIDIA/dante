# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Verify the durability ordering required by journals before a remote write."""

import errno
import json
from pathlib import Path
import os
import stat
import sys
import tempfile
import unittest
from unittest import mock

sys.path.insert(0, str(Path(__file__).parents[1] / "scripts"))
import nico_common as common
import nico_connections
import nico_read


class RegistryMigrationTests(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.home = Path(directory.name)
        self.current = self.home / ".config/dsx-codex-plugin/connections.json"
        self.legacy = self.home / ".config/nico-codex-plugin/connections.json"
        patch = mock.patch.object(Path, "home", return_value=self.home)
        patch.start()
        self.addCleanup(patch.stop)
        patch = mock.patch.dict(os.environ, {}, clear=True)
        patch.start()
        self.addCleanup(patch.stop)

    def test_fresh_install_uses_dsx_without_creating_state(self):
        self.assertEqual(nico_connections.registry_path(), self.current)
        self.assertEqual(nico_read.registry_path(), self.current)
        self.assertFalse(self.current.parent.exists())

    def test_legacy_registry_is_read_and_updated_in_place(self):
        original = {"version": 1, "default": "lab", "connections": {
            "lab": {"rest": {"base_url": "https://nico.example.com", "org": "lab"},
                    "auth": {"type": "token_command", "command": ["/private/token-helper"]}}
        }}
        common.atomic_json(self.legacy, original)
        self.assertEqual(nico_connections.registry_path(), self.legacy)
        self.assertEqual(nico_read.registry_path(), self.legacy)
        self.assertEqual(nico_connections.load(nico_connections.registry_path()), original)
        name, connection = nico_read.load_connection()
        self.assertEqual(name, "lab")
        self.assertEqual(connection["auth"], original["connections"]["lab"]["auth"])
        self.assertEqual(connection["rest"]["org"], "lab")
        updated = dict(original, default=None)
        with common.locked_file(nico_connections.registry_path()):
            common.atomic_json(nico_connections.registry_path(), updated)
        self.assertEqual(json.loads(nico_read.registry_path().read_text()), updated)
        self.assertFalse(self.current.exists())

    def test_dsx_registry_wins_when_both_exist(self):
        for path in (self.legacy, self.current):
            common.atomic_json(path, {"version": 1, "default": None, "connections": {}})
        self.assertEqual(nico_connections.registry_path(), self.current)
        self.assertEqual(nico_read.registry_path(), self.current)

    def test_explicit_registry_overrides_both_defaults(self):
        for path in (self.legacy, self.current):
            common.atomic_json(path, {"version": 1, "default": None, "connections": {}})
        with mock.patch.dict(os.environ, {"NICO_CONNECTIONS_FILE": str(self.home / "custom.json")}):
            self.assertEqual(nico_connections.registry_path(), self.home / "custom.json")
            self.assertEqual(nico_read.registry_path(), self.home / "custom.json")


@unittest.skipIf(os.name == "nt", "Windows does not expose POSIX directory fsync")
class AtomicJsonTests(unittest.TestCase):
    def test_new_state_flushes_data_before_replace_and_directory_before_return(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "run.json"
            events = []
            original_sync, original_replace = os.fsync, os.replace

            def sync(descriptor):
                events.append("directory" if stat.S_ISDIR(os.fstat(descriptor).st_mode) else "file")
                return original_sync(descriptor)

            def replace(source, destination):
                events.append("replace")
                return original_replace(source, destination)

            with mock.patch.object(common.os, "fsync", side_effect=sync), mock.patch.object(common.os, "replace", side_effect=replace):
                common.atomic_json(path, {"state": "uncertain"})
            self.assertEqual(["file", "replace", "directory"], events)
            self.assertEqual({"state": "uncertain"}, json.loads(path.read_text()))
            self.assertEqual(0o600, stat.S_IMODE(path.stat().st_mode))

    def test_unsupported_directory_sync_does_not_report_success(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "run.json"
            original_sync = os.fsync

            def sync(descriptor):
                if stat.S_ISDIR(os.fstat(descriptor).st_mode):
                    raise OSError(errno.EINVAL, "directory syncing unsupported")
                return original_sync(descriptor)

            with mock.patch.object(common.os, "fsync", side_effect=sync), self.assertRaises(OSError):
                common.atomic_json(path, {"state": "uncertain"})
            # Replacement may have happened; callers must treat failure as
            # uncertainty and must not issue the intended remote write.
            self.assertEqual({"state": "uncertain"}, json.loads(path.read_text()))


if __name__ == "__main__":
    unittest.main()
