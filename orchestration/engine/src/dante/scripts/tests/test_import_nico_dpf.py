#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Check that runtime refreshes preserve and verify the existing profile."""

import hashlib
import importlib.util
import json
from pathlib import Path
import tempfile
import unittest


SCRIPT = Path(__file__).resolve().parents[1] / "import_nico_dpf.py"
SPEC = importlib.util.spec_from_file_location("import_nico_dpf", SCRIPT)
IMPORTER = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(IMPORTER)


class RuntimeRefreshTests(unittest.TestCase):
    def setUp(self):
        self.directory = tempfile.TemporaryDirectory()
        self.addCleanup(self.directory.cleanup)
        root = Path(self.directory.name)
        self.source, self.reference, self.profile = [root / name for name in ("source", "reference", "profile")]
        for directory in (self.source, self.reference, self.profile):
            directory.mkdir()
        self.entries = []
        self.add_snapshot("examples/nico-local-dpf/vm.yaml", "_dpf/vm.yaml", b"preserved stack\n")
        self.add_snapshot("library/dpu/build/install.sh", "library/dpu/build/install.sh", b"local recipe\n")
        self.add_snapshot("devices/mlx5/obsolete.go", "devices/mlx5/obsolete.go.txt", b"old device\n")
        self.add_snapshot("internal/devicefs/filesystem.go", "internal/devicefs/filesystem.go.txt", b"old runtime\n")
        self.manifest = {"source_revision": "a" * 40, "files": self.entries}
        (self.reference / "manifest.json").write_text(json.dumps(self.manifest))
        for name, content in {
            "go.mod": b"module github.com/nvidia-dev/vmctl\n",
            "go.sum": b"",
            "devices/mlx5/device.go": b'package mlx5\nimport "github.com/nvidia-dev/vmctl/internal/newdep"\n',
            "devices/rshim/device.go": b"package rshim\n",
            "devices/power_reset_controller/device.go": b"package power_reset_controller\n",
            "pkg/device/device.go": b"package device\n",
            "internal/devicefs/filesystem.go": b"package devicefs\n",
            "internal/newdep/new.go": b"package newdep\n",
            "library/dpu/build/install.sh": b"unrelated upstream recipe\n",
        }.items():
            path = self.source / name
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_bytes(content)

    def add_snapshot(self, name, storage, content):
        target = self.profile / storage[5:] if storage.startswith("_dpf/") else self.reference / storage
        target.parent.mkdir(parents=True, exist_ok=True)
        target.write_bytes(content)
        self.entries.append(dict(path=name, storage=storage, sha256=hashlib.sha256(content).hexdigest()))

    def test_refresh_preserves_profile_and_resolves_new_runtime_dependencies(self):
        files, manifest = IMPORTER.refresh_runtime(self.source, self.reference, self.profile)
        self.assertEqual(manifest, self.manifest)
        self.assertEqual(files["examples/nico-local-dpf/vm.yaml"], b"preserved stack\n")
        self.assertEqual(files["library/dpu/build/install.sh"], b"local recipe\n")
        self.assertEqual(files["internal/devicefs/filesystem.go"], b"package devicefs\n")
        self.assertEqual(files["internal/newdep/new.go"], b"package newdep\n")
        self.assertEqual(files["devices/rshim/device.go"], b"package rshim\n")
        self.assertNotIn("devices/mlx5/obsolete.go", files)

    def test_modified_snapshot_is_rejected(self):
        (self.profile / "vm.yaml").write_bytes(b"unrecorded modification\n")
        with self.assertRaisesRegex(ValueError, "snapshot checksum mismatch"):
            IMPORTER.refresh_runtime(self.source, self.reference, self.profile)

    def test_runtime_refresh_omits_redundant_root_license(self):
        self.add_snapshot("LICENSE", "LICENSE", b"upstream root license\n")
        (self.reference / "manifest.json").write_text(json.dumps(self.manifest))
        files, _ = IMPORTER.refresh_runtime(self.source, self.reference, self.profile)
        self.assertNotIn("LICENSE", files)

    def test_snapshot_storage_cannot_escape(self):
        self.entries[0]["storage"] = "_dpf/../outside"
        (self.reference / "manifest.json").write_text(json.dumps(self.manifest))
        with self.assertRaisesRegex(ValueError, "invalid snapshot destination"):
            IMPORTER.refresh_runtime(self.source, self.reference, self.profile)


if __name__ == "__main__":
    unittest.main()
