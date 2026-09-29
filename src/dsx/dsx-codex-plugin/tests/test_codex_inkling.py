# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Check the dedicated Inkling desktop launcher without calling inference."""

import importlib.util
import json
from pathlib import Path
import sys
import tempfile
import unittest
from unittest.mock import patch

SCRIPTS = Path(__file__).resolve().parents[1] / "scripts"
sys.path.insert(0, str(SCRIPTS))
spec = importlib.util.spec_from_file_location("codex_inkling", SCRIPTS / "codex_inkling.py")
inkling = importlib.util.module_from_spec(spec)
spec.loader.exec_module(inkling)


class InklingLauncherTests(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory()
        self.addCleanup(self.temporary.cleanup)
        self.home = Path(self.temporary.name)
        self.state = self.home / "instances"
        self.home_patch = patch.object(Path, "home", return_value=self.home)
        self.home_patch.start()
        self.addCleanup(self.home_patch.stop)

    def test_first_launch_uses_requested_backend(self):
        command = inkling.desktop_arguments([
            "--state-dir", str(self.state), "--prepare-only", "--no-auth",
        ])
        self.assertEqual(command[:2], ["custom", "inkling"])
        self.assertEqual(command[command.index("--base-url") + 1],
                         "https://inference-api.nvidia.com/v1")
        self.assertEqual(command[command.index("--model") + 1],
                         "nvidia/thinkingmachines/inkling")
        self.assertIn("--no-auth", command)
        self.assertNotIn("/chat/completions", command)

    def test_existing_instance_relaunches_without_backend_options(self):
        root = self.state / "inkling"
        root.mkdir(parents=True)
        (root / "backend.json").write_text(json.dumps({"model": inkling.MODEL}))
        command = inkling.desktop_arguments(["--state-dir", str(self.state), "--prepare-only"])
        self.assertEqual(command, [
            "custom", "inkling", "--state-dir", str(self.state), "--prepare-only",
        ])

    def test_existing_instance_rejects_backend_changes(self):
        root = self.state / "inkling"
        root.mkdir(parents=True)
        (root / "backend.json").write_text("{}")
        with self.assertRaises(SystemExit):
            inkling.desktop_arguments([
                "--state-dir", str(self.state), "--context-window", "65536",
            ])


if __name__ == "__main__":
    unittest.main()
