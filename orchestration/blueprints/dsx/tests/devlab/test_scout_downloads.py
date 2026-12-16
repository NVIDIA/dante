# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
import hashlib
from importlib import util
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import patch

path = Path(__file__).resolve().parents[2] / "devlab/container/rack/host-os/prefetch-scout-packages.py"
spec = util.spec_from_file_location("scout_downloads", path)
downloads = util.module_from_spec(spec)
spec.loader.exec_module(downloads)


class ScoutDownloadTests(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.archives = Path(tmp.name)
        self.name = "test.deb"
        self.entry = ("https://developer.download.nvidia.com/test.deb", self.name, 4,
                      hashlib.sha256(b"data").hexdigest())

    def test_recovers_on_tenth_retry_and_resumes_bytes(self):
        calls = 0

        def transfer(command, **kwargs):
            nonlocal calls
            partial = Path(command[command.index("--output") + 1])
            calls += 1
            if calls == 1:
                partial.write_bytes(b"da")
            else:
                self.assertEqual(partial.read_bytes(), b"da")
                self.assertEqual(command[command.index("--continue-at") + 1], "-")
            if calls == 11:
                partial.write_bytes(b"data")
                return subprocess.CompletedProcess(command, 0, "206")
            return subprocess.CompletedProcess(command, 28, "206")

        with patch.object(downloads.subprocess, "run", side_effect=transfer), patch.object(downloads.time, "sleep") as sleep:
            downloads.fetch(self.entry, self.archives)
        self.assertEqual((self.archives / self.name).read_bytes(), b"data")
        self.assertEqual([c.args[0] for c in sleep.call_args_list], [1, 2, 4, 8, 16, 30, 30, 30, 30, 30])

    def test_exhaustion_and_permanent_failures_never_publish(self):
        for code, status, count in ((22, "503", 11), (22, "404", 1), (60, "000", 1)):
            with self.subTest(status=status), patch.object(downloads.subprocess, "run",
                    return_value=subprocess.CompletedProcess(["curl"], code, status)) as run, patch.object(downloads.time, "sleep"):
                with self.assertRaises(subprocess.CalledProcessError):
                    downloads.fetch(self.entry, self.archives)
                self.assertEqual(run.call_count, count)
                self.assertEqual(list(self.archives.iterdir()), [])

    def test_rejected_range_restarts_and_corrupt_archive_is_rejected(self):
        remaining = iter(((28, "200"), (33, "200"), (0, "200")))

        def transfer(command, **kwargs):
            code, status = next(remaining)
            partial = Path(command[command.index("--output") + 1])
            if code == 28:
                partial.write_bytes(b"da")
            elif code == 33:
                self.assertEqual(partial.read_bytes(), b"da")
            else:
                self.assertFalse(partial.exists())
                partial.write_bytes(b"xxxx")
            return subprocess.CompletedProcess(command, code, status)

        with patch.object(downloads.subprocess, "run", side_effect=transfer), patch.object(downloads.time, "sleep"):
            with self.assertRaisesRegex(ValueError, "differs from the APT index"):
                downloads.fetch(self.entry, self.archives)
        self.assertEqual(list(self.archives.iterdir()), [])
