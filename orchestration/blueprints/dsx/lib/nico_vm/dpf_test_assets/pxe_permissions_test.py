#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Exercise cache identity and fail-closed checks for copied mkosi permissions."""
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import unittest

HELPER = Path(sys.argv.pop(1)).resolve()


class PXEPermissions(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        self.snapshot = self.root / "snapshot"
        (self.snapshot / "dante").mkdir(parents=True)
        (self.snapshot / "dante-source-manifest.json").write_text("fixture\n")
        shutil.copyfile(HELPER, self.snapshot / "dante" / HELPER.name)
        self.source = self.root / "source"
        self.usr = self.source / "pxe/mkosi.profiles/qcow-imager-aarch64/mkosi.skeleton/usr"
        self.usr.mkdir(parents=True)
        self.file = self.usr / "fixture"
        self.file.write_text("public source\n")
        # Set the public checkout modes inside the private temporary directory.
        # Each negative case then changes just the permission it exercises.
        for path in self.source.rglob("*"):
            path.chmod(0o755 if path.is_dir() else 0o644)
        self.assets = self.root / "assets"
        self.assets.mkdir()
        self.scout = self.root / "scout"
        self.scout.write_bytes(b"scout")
        self.env = dict(os.environ, DANTE_DPF_SOURCE=str(self.snapshot),
                        GIT_CONFIG_NOSYSTEM="1", GIT_CONFIG_GLOBAL="/dev/null")
        for args in [("init", "--quiet"), ("add", "."),
                     ("-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid",
                      "commit", "--quiet", "-m", "fixture")]:
            subprocess.run(["git", "-C", str(self.source), *args], env=self.env,
                           check=True, capture_output=True)

    def calculate(self):
        return subprocess.run([sys.executable, str(HELPER), "static", "base-id",
                               str(self.source), str(self.assets), str(self.scout)],
                              env=self.env, capture_output=True, text=True)

    def test_directory_modes_are_build_inputs(self):
        first = self.calculate()
        self.assertEqual(first.returncode, 0, first.stderr)
        self.usr.chmod(0o775)
        second = self.calculate()
        self.assertEqual(second.returncode, 0, second.stderr)
        self.assertNotEqual(first.stdout, second.stdout)
        self.assertEqual(second.stdout, self.calculate().stdout)

    def test_restrictive_directory_or_file_cannot_reuse_cache(self):
        for path, mode, restored in [(self.usr, 0o700, 0o755), (self.file, 0o600, 0o644)]:
            with self.subTest(path=path):
                path.chmod(mode)
                result = self.calculate()
                self.assertNotEqual(result.returncode, 0)
                self.assertEqual(result.stdout, "")
                self.assertIn("recreate the lab checkout", result.stderr)
                path.chmod(restored)


if __name__ == "__main__":
    unittest.main()
