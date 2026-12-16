# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Test pinned source assembly without network access."""
import hashlib
import io
import json
import os
from pathlib import Path
import sys
import tarfile
import tempfile
import unittest
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
from source_archives import restore_sources


class SourceArchives(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.stage = Path(temp.name)
        self.root = self.stage / 'inputs'
        self.root.mkdir()
        (self.stage / 'profile').mkdir()
        self.pin = dict(repository='dsx-ai-factory/vmctl', revision='a' * 40, include=['pkg/*'])
        self.spec = dict(root='inputs', profile='profile', profile_path='examples/nico', archives=[self.pin])
        cache = patch.dict(os.environ, XDG_CACHE_HOME=str(self.stage))
        cache.start()
        self.addCleanup(cache.stop)
        archive = self.stage / 'fixture.tar.gz'
        with tarfile.open(archive, 'w:gz') as bundle:
            for name in ['pkg/main.go', 'examples/remote.sh', 'unlisted', 'pkg/unused_test.go']:
                info = tarfile.TarInfo('project-revision/' + name)
                info.size = len(b'package main')
                bundle.addfile(info, io.BytesIO(b'package main'))
        self.pin['sha256'] = hashlib.sha256(archive.read_bytes()).hexdigest()
        self.archive = self.stage / 'dante/sources' / (self.pin['sha256'] + '.tar.gz')
        self.archive.parent.mkdir(parents=True)
        archive.rename(self.archive)

    def restore(self):
        restore_sources(self.stage, self.spec)

    @patch('source_archives.subprocess.run', side_effect=AssertionError('network access'))
    def test_cached_archive_restores_only_matching_files(self, _):
        self.restore()
        self.assertEqual((self.root / 'pkg/main.go.txt').read_bytes(), b'package main')
        self.assertFalse((self.stage / 'outside').exists())
        self.assertFalse((self.root / 'unlisted').exists())

    def test_invalid_archive_cannot_enter_cache(self):
        self.archive.write_bytes(b'damaged')

        def download(command, **kwargs):
            Path(command[command.index('--output') + 1]).write_bytes(b'wrong archive')

        with patch('source_archives.subprocess.run', side_effect=download):
            with self.assertRaisesRegex(ValueError, 'archive checksum mismatch'):
                self.restore()
        self.assertEqual(self.archive.read_bytes(), b'damaged')

    def test_only_pinned_core_and_library_sources_are_accepted(self):
        self.pin['repository'] = 'example/other'
        with self.assertRaisesRegex(ValueError, 'unsupported VM dependency'):
            self.restore()

    def test_missing_inputs_and_remote_examples_are_rejected(self):
        for glob in ['does-not-exist/*', 'examples/*']:
            with self.subTest(glob=glob), patch.dict(self.pin, include=[glob]):
                with self.assertRaisesRegex(ValueError, 'unmatched dependency'):
                    self.restore()

    def test_local_files_win_and_profile_is_inventoried(self):
        (self.root / 'pkg').mkdir()
        (self.root / 'pkg/main.go.txt').write_bytes(b'package local')
        (self.stage / 'profile/vm.yaml').write_bytes(b'test')
        self.restore()
        inventory = json.loads((self.root / 'manifest.json').read_text())['files']
        self.assertEqual([item['path'] for item in inventory], ['examples/nico/vm.yaml', 'pkg/main.go'])
        self.assertEqual(inventory[0]['storage'], '_dpf/vm.yaml')
        self.assertEqual(inventory[1]['sha256'], hashlib.sha256(b'package local').hexdigest())

    def test_invalid_storage_is_rejected(self):
        self.spec['root'] = '../outside'
        with self.assertRaisesRegex(ValueError, 'unsafe assembly path'):
            self.restore()
