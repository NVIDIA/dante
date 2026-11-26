# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
import io
import json
from pathlib import Path
from tempfile import TemporaryDirectory
from types import SimpleNamespace
import unittest
from unittest.mock import patch
import runner


class RegisteredResumeTests(unittest.TestCase):
    def test_confirmed_registration_only_observes_matching_identity(self):
        for mismatch in ('', 'stack', 'site', 'chassis'):
            with self.subTest(mismatch=mismatch), TemporaryDirectory() as root:
                directory = Path(root)
                draft = {'siteId': 'site-a', 'chassisSerialNumber': '020000040004', 'bmcMacAddress': '02:00:00:04:00:04'}
                (directory/'expected-machine.json').write_text(json.dumps(draft))
                job = {'id': 'job', 'name': 'owned-host', 'number': 4, 'hostName': 'nico-local-host-4', 'stack': 'nico-managed-4', 'expectedMachineId': 'expected-4', 'registrationAttempted': True, 'status': 'running'}
                conf = {'job': job, 'jobDirectory': root, 'runtimeDirectory': root, 'workingDirectory': root, 'kubectlPath': 'kubectl', 'cliNamespace': 'ops', 'restURL': 'http://rest'}
                commands = []
                requests = []
                def command(args, **kwargs):
                    commands.append(args)
                    self.assertEqual(args[3:], ['inspect', 'nico-local-host-4'])
                    return SimpleNamespace(returncode=0, stdout=json.dumps({'name': 'nico-local-host-4', 'stack': 'other-stack' if mismatch == 'stack' else 'nico-managed-4'}), stderr='')
                class Response(io.BytesIO):
                    def __enter__(self): return self
                    def __exit__(self, *_): self.close()
                def rest(request, **kwargs):
                    requests.append(request)
                    self.assertEqual(request.method, 'GET')
                    if '/expected-machine/' in request.full_url:
                        response = dict(draft, id='expected-4', machineId='machine-4')
                        if mismatch == 'site': response['siteId'] = 'other-site'
                    else:
                        response = {'id': 'machine-4', 'siteId': 'site-a', 'serialNumber': 'wrong' if mismatch == 'chassis' else draft['chassisSerialNumber'], 'status': 'Ready'}
                    return Response(json.dumps(response).encode())
                with patch.object(runner.sys, 'stdin', io.StringIO(json.dumps(conf))), patch.object(runner.subprocess, 'run', command), patch.object(runner.urllib.request, 'urlopen', rest):
                    if mismatch:
                        with self.assertRaises(SystemExit): runner.main()
                    else:
                        runner.main()
                result = json.loads((directory/'status.json').read_text())
                self.assertEqual(result['status'], 'failed' if mismatch else 'complete')
                self.assertEqual(len(commands), 1)
                if not mismatch:
                    self.assertEqual(result['machineId'], 'machine-4')
                    self.assertEqual(result['machineStatus'], 'Ready')


if __name__ == '__main__':
    unittest.main()
