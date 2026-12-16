# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Verify the DSX source boundary and first-boot preparation without a VM."""
import json
import os
from pathlib import Path
import subprocess
import tempfile
import unittest


DSX = Path(__file__).resolve().parents[2] / 'blueprints/dsx'
ASSETS = DSX / 'lib/nico_vm/assets'


class NICoInputs(unittest.TestCase):
    def test_only_core_and_library_supply_vm_inputs(self):
        pins = json.loads((DSX / 'blueprint.yaml').read_text())['source_inputs']['archives']
        self.assertEqual({pin['repository'] for pin in pins},
                         {'dsx-ai-factory/vmctl', 'dsx-ai-factory/vmctl-library'})
        for pin in pins:
            self.assertRegex(pin['revision'], r'^[a-f0-9]{40}$')
            self.assertRegex(pin['sha256'], r'^[a-f0-9]{64}$')
            for pattern in pin['include']:
                self.assertNotIn(pattern.split('/')[0], ('examples', 'stock'))
        self.assertFalse((ASSETS / 'reference/manifest.json').exists())
        self.assertTrue((ASSETS / 'reference/examples/nico-local-dpf/verify-dpf.sh').is_file())

    def test_prepare_only_detaches_blank_dpu_media_once(self):
        with tempfile.TemporaryDirectory() as temporary:
            work = Path(temporary)
            cli = work / 'vm'
            cli.write_text("""#!/bin/sh
set -eu
cd "$VM_STATE_DIR"
shift 2
case "$1" in
  inspect) cat info ;;
  kill) echo kill >>calls ;;
  machine) test "$2" = detach-config-drive
    echo detach >>calls
    echo '{"image":"nico-local-dpf/dpu-target","state":"stopped"}' >info ;;
  start) echo start >>calls
    echo '{"image":"nico-local-dpf/dpu-target","state":"running"}' >info ;;
  *) exit 2 ;;
esac
""")
            cli.chmod(0o755)

            def prepare():
                return subprocess.run(['bash', ASSETS / 'adapter/prepare-targets.sh', '1'],
                                      env=dict(os.environ, VM_BIN=str(cli), VM_STATE_DIR=str(work)),
                                      text=True, capture_output=True, timeout=5)
            info = work / 'info'
            info.write_text(json.dumps(dict(image='other', state='running', config_drive_path='seed')))
            self.assertNotEqual(prepare().returncode, 0)
            self.assertFalse((work / 'calls').exists())
            info.write_text(json.dumps(dict(image='nico-local-dpf/dpu-target:latest',
                                            state='running', config_drive_path='seed')))
            for _ in range(2):
                result = prepare()
                self.assertEqual(result.returncode, 0, result.stderr)
            self.assertEqual((work / 'calls').read_text().splitlines(), ['kill', 'detach', 'start'])
