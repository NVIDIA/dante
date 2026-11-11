#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Run the lab's file checksums as Python 3.10 does: without hashlib.file_digest."""
import hashlib
import importlib.util
import json
from pathlib import Path
import re
import runpy
import sys
import tempfile
import unittest
from unittest.mock import patch

# Loading the assets must not leave bytecode caches in the embedded trees.
sys.dont_write_bytecode = True
HERE = Path(__file__).resolve().parent
ASSETS = HERE.parent / 'assets'
REPOSITORY_SOURCE = HERE.parents[3]
VENDORED_VM = REPOSITORY_SOURCE.parent / 'vm'
PAYLOAD = b'vendor payload' * 100000
PAYLOAD_SHA256 = hashlib.sha256(PAYLOAD).hexdigest()


def without_file_digest():
    """Remove hashlib.file_digest for the duration of a test, as on Python 3.10."""
    patcher = patch.dict(hashlib.__dict__)
    patcher.start()
    hashlib.__dict__.pop('file_digest', None)
    return patcher


def load(path):
    spec = importlib.util.spec_from_file_location(path.stem.replace('-', '_'), path)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


def heredoc(script, marker):
    match = re.search(rf"<<'{marker}'\n(.*?)\n{marker}\n", script.read_text(), re.DOTALL)
    if match is None:
        raise AssertionError(f'{script}: no {marker} heredoc')
    return match.group(1)


class FileDigestFallbackTest(unittest.TestCase):
    def setUp(self):
        self.addCleanup(without_file_digest().stop)
        self.assertNotIn('file_digest', hashlib.__dict__)
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.directory = Path(directory.name)
        self.payload = self.directory / 'vendor.bfb'
        self.payload.write_bytes(PAYLOAD)

    def test_stock_bfb_publisher_digest(self):
        module = load(ASSETS / 'reference/stock/examples/nico-local/rshim/publish-stock-bfb.py')
        self.assertEqual(module.digest(self.payload), PAYLOAD_SHA256)
        empty = self.directory / 'empty.bfb'
        empty.write_bytes(b'')
        self.assertEqual(module.digest(empty), hashlib.sha256(b'').hexdigest())

    def test_stock_bfb_publisher_rejects_a_mismatch_before_publishing(self):
        module = load(ASSETS / 'reference/stock/examples/nico-local/rshim/publish-stock-bfb.py')
        with self.assertRaisesRegex(ValueError, 'checksum mismatch.*' + PAYLOAD_SHA256):
            module.publish(self.payload, pin={'sha256': '0' * 64})

    def test_hbn_upgrade_digest(self):
        module = load(ASSETS / 'nico-local/dpu/upgrade-hbn-image.py')
        self.assertEqual(module.digest(self.payload), PAYLOAD_SHA256)

    def test_standalone_rshim_boot_checks_the_image(self):
        # The image is not the pinned BFB, so the script stops at its checksum
        # assertion and reports the digest it computed.
        for root in (ASSETS / 'reference', VENDORED_VM):
            with self.subTest(root=str(root)):
                with patch.object(sys, 'argv', ['boot.py', str(self.payload)]):
                    with self.assertRaises(AssertionError) as raised:
                        runpy.run_path(str(root / 'devices/rshim/standalone/boot.py'), run_name='__main__')
                self.assertEqual(str(raised.exception), PAYLOAD_SHA256)

    def test_standalone_dms_probe_checks_the_official_bfb(self):
        for root in (ASSETS / 'reference', VENDORED_VM):
            with self.subTest(root=str(root)):
                code = heredoc(root / 'devices/rshim/standalone/dms-probe.sh', 'VERIFY')
                with patch.object(sys, 'argv', ['verify', str(self.payload)]):
                    with self.assertRaises(AssertionError) as raised:
                        exec(compile(code, 'dms-probe-verify', 'exec'), {'__name__': '__main__'})
                self.assertEqual(str(raised.exception), PAYLOAD_SHA256)

    def test_stock_rshim_verifier_checks_the_installed_bfb(self):
        code = heredoc(ASSETS / 'reference/stock/examples/nico-local/rshim/verify.sh', 'PY')
        journal = self.directory / 'rshim/job'
        journal.mkdir(parents=True)
        (journal / 'installation.json').write_text(json.dumps({'phase': 'booted'}))
        (journal / 'stock.bfb').write_bytes(PAYLOAD)
        pin = self.directory / 'stock-bfb.json'
        pin.write_text(json.dumps({'sha256': PAYLOAD_SHA256}))
        code = code.replace("'/var/lib/nico-local/rshim'", repr(str(self.directory / 'rshim')))
        code = code.replace("'/usr/share/nico-local/rshim/stock-bfb.json'", repr(str(pin)))
        self.assertNotIn('/var/lib/nico-local', code)
        with patch('pathlib.Path.is_char_device', return_value=True), patch('builtins.print') as printed:
            exec(compile(code, 'verify-installed-bfb', 'exec'), {'__name__': '__main__'})
        printed.assert_called_once_with(f'Installed unchanged vendor BFB: {PAYLOAD_SHA256}')

    def test_no_file_digest_calls_remain(self):
        # Hosts, BMCs and guests may run Python 3.10, which lacks file_digest.
        # Also scan Python that Go code embeds, and the bundle consumer in
        # ci/dsx-publication. Tests may name the API to remove it.
        roots = [ASSETS, VENDORED_VM / 'devices', REPOSITORY_SOURCE / 'pkg/nvcf_sample', HERE.parent,
                 REPOSITORY_SOURCE.parent.parent / 'ci/dsx-publication']
        call = re.compile(r'hashlib\.file_digest\s*\(|from\s+hashlib\s+import\b[^\n]*\bfile_digest\b')
        found = [str(path) for root in roots for path in root.rglob('*')
                 if path.is_file() and path.suffix in ('.py', '.sh', '.go', '')
                 and 'tests' not in path.parts and path.parent != HERE and not path.name.endswith('_test.go')
                 and call.search(path.read_text(errors='ignore'))]
        self.assertEqual(found, [])

    def test_guard_matches_every_file_digest_form(self):
        call = re.compile(r'hashlib\.file_digest\s*\(|from\s+hashlib\s+import\b[^\n]*\bfile_digest\b')
        for source in ('hashlib.file_digest(f, "sha256")', 'hashlib.file_digest (f, "sha256")',
                       'from hashlib import sha256, file_digest'):
            self.assertIsNotNone(call.search(source), source)
        for source in ('def file_digest(path):', '# replaces hashlib.file_digest on Python 3.10'):
            self.assertIsNone(call.search(source), source)


if __name__ == '__main__':
    unittest.main()
