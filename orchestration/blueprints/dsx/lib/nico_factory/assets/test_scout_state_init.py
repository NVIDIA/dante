# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
import os
import stat
import tempfile
import unittest
from pathlib import Path

from scout_state_init import prepare_state


class PrivateScoutState(unittest.TestCase):
    def test_fresh_and_remounted_state_is_owner_only(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            prepare_state(root, os.getuid(), os.getgid())
            receipt = root / "forge" / "receipt"
            receipt.write_text("preserved")
            for path in (root, root / "forge"):
                os.chmod(path, 0o770)  # A subsequent fsGroup mount can widen modes.
            prepare_state(root, os.getuid(), os.getgid())
            self.assertEqual(receipt.read_text(), "preserved")
            for path in (root, root / "forge"):
                self.assertEqual(stat.S_IMODE(path.stat().st_mode), 0o700)
                self.assertEqual(path.stat().st_uid, os.getuid())

    def test_symlink_is_rejected_without_touching_target(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            target = root / "foreign"
            target.mkdir(mode=0o755)
            (root / "forge").symlink_to(target, target_is_directory=True)
            with self.assertRaises(ValueError):
                prepare_state(root, os.getuid(), os.getgid())
            self.assertEqual(stat.S_IMODE(target.stat().st_mode), 0o755)


if __name__ == "__main__":
    unittest.main()
