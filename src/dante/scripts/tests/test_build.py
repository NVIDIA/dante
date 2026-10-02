# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Exercise the build wrapper with tool doubles; no Git repository mutations."""
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest


class BuildTests(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.root = Path(temporary.name).resolve()
        self.repo = self.root / "worktree with spaces"
        scripts = self.repo / "src/dante/scripts"
        scripts.mkdir(parents=True)
        self.wrapper = scripts / "build.sh"
        shutil.copyfile(Path(__file__).parents[1] / "build.sh", self.wrapper)
        self.bin = self.root / "bin"
        self.bin.mkdir()
        self.record = self.root / "go.json"
        self.gitdir = self.root / "main/.git/worktrees/demo"
        self.env = {k: v for k, v in os.environ.items() if not k.startswith("GIT_")}
        self.env.update(PATH=str(self.bin) + os.pathsep + self.env["PATH"],
                        BUILD_RECORD=str(self.record), TEST_GIT_DIR=str(self.gitdir))
        self.tool("go", """import json, os, sys
from pathlib import Path
Path(os.environ["BUILD_RECORD"]).write_text(json.dumps({
 "args":sys.argv[1:], "git_dir":os.environ.get("GIT_DIR"),
 "work_tree":os.environ.get("GIT_WORK_TREE")}))
""")
        self.tool("git", """import os, sys
if os.environ.get("GIT_DIR") or os.environ.get("GIT_WORK_TREE"):
 sys.exit(8)
if sys.argv[1:] != ["-C", os.environ["TEST_REPO"], "rev-parse", "--absolute-git-dir"]:
 sys.exit(9)
print(os.environ["TEST_GIT_DIR"])
""")
        self.env["TEST_REPO"] = str(self.repo)

    def tool(self, name, code):
        path = self.bin / name
        path.write_text("#!/usr/bin/env python3\n" + code)
        path.chmod(0o755)

    def run_build(self):
        return subprocess.run(["bash", str(self.wrapper), "-o", "binary with spaces"],
                              cwd=self.repo / "src/dante", env=self.env,
                              capture_output=True, text=True)

    def test_linked_worktree_overrides_ancestor_metadata_and_preserves_arguments(self):
        (self.repo / ".git").write_text("gitdir: " + str(self.gitdir))
        self.env.update(GIT_DIR="/wrong/ancestor/.git", GIT_WORK_TREE="/wrong/ancestor")
        result = self.run_build()
        self.assertEqual(result.returncode, 0, result.stderr)
        record = json.loads(self.record.read_text())
        self.assertEqual(record["git_dir"], str(self.gitdir))
        self.assertEqual(record["work_tree"], str(self.repo))
        self.assertEqual(record["args"], ["build", "-o", "binary with spaces"])

    def test_source_archive_and_regular_checkout_do_not_require_git_resolution(self):
        self.tool("git", "import sys; sys.exit(10)\n")
        for normal_checkout in (False, True):
            if normal_checkout:
                (self.repo / ".git").mkdir()
            result = self.run_build()
            self.assertEqual(result.returncode, 0, result.stderr)
            record = json.loads(self.record.read_text())
            self.assertIsNone(record["git_dir"])
            self.assertIsNone(record["work_tree"])

    def test_invalid_worktree_stops_before_build(self):
        (self.repo / ".git").write_text("gitdir: missing")
        self.tool("git", "import sys; sys.exit(7)\n")
        result = self.run_build()
        self.assertEqual(result.returncode, 7)
        self.assertFalse(self.record.exists())


if __name__ == "__main__":
    unittest.main()
