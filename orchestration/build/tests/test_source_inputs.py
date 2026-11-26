# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Local Terraform/native caches cannot enter a fresh source assembly implicitly."""
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
import assemble


class SourceInputs(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory()
        self.addCleanup(self.temporary.cleanup)
        self.root = Path(self.temporary.name).resolve()
        subprocess.run(['git', 'init', '--quiet', str(self.root)], check=True)
        (self.root / '.gitignore').write_text('.terraform/\n*.tfstate\ncached.bin\n')
        self.source = self.root / 'engine'
        self.source.mkdir()
        self.scope = patch.object(assemble, 'ROOT', self.root)
        self.scope.start()
        self.addCleanup(self.scope.stop)

    def test_ignored_caches_and_state_are_excluded_but_new_source_is_included(self):
        (self.source / 'client.go').write_text('package example\n')
        (self.source / 'example.tfstate').write_text('private state')
        (self.source / '.terraform').mkdir()
        (self.source / '.terraform/plugin').write_text('cached provider')
        self.assertEqual(set(assemble.tree_manifest(self.source)), {'client.go'})

    def test_ignored_artifact_requires_explicit_checksum_dependency_copy(self):
        artifact = self.source / 'cached.bin'
        artifact.write_bytes(b'locked artifact')
        target = self.root / 'stage/input.bin'
        with self.assertRaisesRegex(ValueError, 'checksummed dependency'):
            assemble.copy(artifact, target)
        assemble.copy(artifact, target, include_ignored=True)
        self.assertEqual(target.read_bytes(), b'locked artifact')

    def test_symlink_parent_cannot_escape_the_source_boundary(self):
        external = self.root / 'private'
        external.mkdir()
        (external / 'secret.txt').write_text('private')
        (self.source / 'alias').symlink_to(external, target_is_directory=True)
        with self.assertRaisesRegex(ValueError, 'symlink'):
            list(assemble.files(self.source / 'alias/secret.txt'))


if __name__ == '__main__':
    unittest.main()
