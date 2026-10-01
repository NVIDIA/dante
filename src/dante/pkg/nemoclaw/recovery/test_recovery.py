# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch
import recovery


class RecoveryTests(unittest.TestCase):
    def test_install_and_remove_only_owned_units(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            units = root / 'units'
            units.mkdir()
            cli = root / 'nemoclaw'
            cli.write_text('#!/bin/sh\nexit 0\n')
            cli.chmod(0o700)
            proxy = root / 'proxy.py'
            proxy.write_text('pass\n')
            with patch.object(recovery, 'ROOT', root / 'state'), patch.object(recovery, 'UNITS', units), patch.object(recovery, 'SOURCE', Path(recovery.__file__).read_text(), create=True), patch.object(recovery, 'command') as command, patch.object(Path, 'is_dir', return_value=True):
                recovery.install('alpha', str(cli), 18789, str(proxy), ['127.0.0.1', '18000', '127.0.0.1', '8000'])
                name = recovery.identity('alpha')
                self.assertIn('Requires=docker.service', (units / (name + '.service')).read_text())
                self.assertIn('RemainAfterExit=yes', (units / (name + '.service')).read_text())
                cfg = json.loads((root / 'state' / name / 'config.json').read_text())
                self.assertEqual(cfg['sandbox'], 'alpha')
                command.assert_any_call('systemctl', 'enable', '--now', name + '-proxy.service')
                command.assert_any_call('systemctl', 'restart', name + '.service', timeout=620)
                unrelated = units / 'unrelated.service'
                unrelated.write_text('unrelated')
            with patch.object(recovery, 'ROOT', root / 'state'), patch.object(recovery, 'UNITS', units), patch.object(recovery, 'command'):
                recovery.remove('alpha')
                self.assertEqual(unrelated.read_text(), 'unrelated')
                self.assertFalse((root / 'state' / name).exists())

    def test_refuses_unowned_unit(self):
        with tempfile.TemporaryDirectory() as directory:
            units = Path(directory)
            path = units / (recovery.identity('alpha') + '.service')
            path.write_text('operator-owned')
            with patch.object(recovery, 'UNITS', units), patch.object(recovery, 'command') as command:
                with self.assertRaisesRegex(RuntimeError, 'unrelated'):
                    recovery.remove('alpha')
                command.assert_not_called()
                self.assertEqual(path.read_text(), 'operator-owned')

    def test_native_failure_never_leaves_ready_receipt(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            (root / 'config.json').write_text(json.dumps(dict(cli='/root/.local/bin/nemoclaw', sandbox='alpha', dashboard_port=0)))
            (root / 'ready.json').write_text('stale')
            with patch.object(recovery, 'command', side_effect=RuntimeError('unhealthy')):
                with self.assertRaises(RuntimeError):
                    recovery.recover(root)
            self.assertFalse((root / 'ready.json').exists())


if __name__ == '__main__':
    unittest.main()
