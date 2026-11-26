# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

import importlib.util
import json
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import patch


spec = importlib.util.spec_from_file_location(
    'hq_token', Path(__file__).resolve().parents[1] / 'portable/hq/hq-token.py')
helper = importlib.util.module_from_spec(spec)
spec.loader.exec_module(helper)


class HQTokenTests(unittest.TestCase):
    def test_credential_renewal_uses_selected_station_and_hides_remote_failures(self):
        with tempfile.TemporaryDirectory() as temporary:
            source = Path(temporary) / 'auth-source.json'
            source.write_text(json.dumps({'ssh_host': 'operator@station.example.com',
                                          'auth_config': '/opt/demo/console/dante.yaml',
                                          'token_url': 'http://127.0.0.1:28082/token'}))
            for code, output, succeeds in [(0, 'example-bearer', True),
                                            (1, 'private diagnostic', False),
                                            (0, 'invalid bearer', False)]:
                with self.subTest(code=code, succeeds=succeeds), \
                        patch.object(helper.shutil, 'which', return_value='/usr/bin/ssh'), \
                        patch.object(helper.subprocess, 'run', return_value=subprocess.CompletedProcess(
                            [], code, stdout=output, stderr='private diagnostic')) as run:
                    if succeeds:
                        self.assertEqual(helper.token(source), output)
                    else:
                        with self.assertRaises(ValueError) as caught:
                            helper.token(source)
                        self.assertNotIn(output, str(caught.exception))
                        self.assertNotIn('private diagnostic', str(caught.exception))
                    self.assertEqual(run.call_args.args[0][-3:],
                                     ['operator@station.example.com', 'python3', '-'])
                    self.assertIn('/opt/demo/console/dante.yaml', run.call_args.kwargs['input'])


if __name__ == '__main__':
    unittest.main()
