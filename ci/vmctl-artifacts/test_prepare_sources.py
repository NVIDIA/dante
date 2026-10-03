# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
import hashlib
import importlib.util
import json
from pathlib import Path
import tempfile
import unittest

spec = importlib.util.spec_from_file_location("prepare_sources", Path(__file__).with_name("prepare-sources.py"))
prepare_sources = importlib.util.module_from_spec(spec)
spec.loader.exec_module(prepare_sources)


class PreparationTests(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory()
        self.addCleanup(self.temporary.cleanup)
        self.root = Path(self.temporary.name)
        self.reference = self.root / "src/dante/pkg/dsx/nico_vm/assets/reference"
        self.reference.mkdir(parents=True)
        adapter = self.root / "src/dante/pkg/dsx/nico_vm/assets/adapter"
        adapter.mkdir()
        (adapter / "helper-cache.sh").write_text("# fixture helper\n")
        (adapter / "configure-helpers.py").write_text("def configure(source): pass\n")
        for name in ("bmc-completion.go.txt", "firmware-completion.go.txt", "nico-local-firmware-ack.service"):
            (adapter / name).write_text("fixture completion adapter\n")
        self.original = b"module github.com/nvidia-dev/vmctl/devices/test\n"
        (self.reference / "module.txt").write_bytes(self.original)
        self.manifest = {"files": [{"path": "devices/test/go.mod", "storage": "module.txt", "sha256": hashlib.sha256(self.original).hexdigest()}]}
        self.output = self.root / "output"

    def run_prepare(self):
        (self.reference / "manifest.json").write_text(json.dumps(self.manifest))
        return prepare_sources.prepare(self.root, self.output)

    def test_hash_checked_before_namespace_rewrite(self):
        report = self.run_prepare()
        self.assertEqual(report["verified_files"], 1)
        self.assertEqual(report["rewritten_files"], 1)
        self.assertEqual((self.output / "devices/test/go.mod").read_bytes(), self.original.replace(b"github.com/nvidia-dev/vmctl", b"github.com/nvidia/dante/src/vm"))
        self.assertEqual((self.reference / "module.txt").read_bytes(), self.original)
        self.assertFalse(list(self.root.rglob("__pycache__")))

    def test_bad_hash_creates_no_output(self):
        self.manifest["files"][0]["sha256"] = "0" * 64
        with self.assertRaisesRegex(ValueError, "checksum mismatch"):
            self.run_prepare()
        self.assertFalse(self.output.exists())

    def test_unsafe_and_duplicate_paths_rejected(self):
        for path in ("../escape", "/absolute", "a//b", "a/./b"):
            with self.subTest(path=path):
                self.manifest["files"][0]["path"] = path
                with self.assertRaisesRegex(ValueError, "invalid snapshot path"):
                    self.run_prepare()
        self.manifest["files"][0]["path"] = "go.mod"
        self.manifest["files"].append(dict(self.manifest["files"][0]))
        with self.assertRaisesRegex(ValueError, "duplicate"):
            self.run_prepare()


if __name__ == "__main__":
    unittest.main()
