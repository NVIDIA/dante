# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
import copy
import importlib.util
from pathlib import Path
import sys
import tempfile
import unittest
from unittest.mock import patch
import hashlib
import yaml

sys.dont_write_bytecode = True
spec = importlib.util.spec_from_file_location('deployment_stack', sys.argv.pop(1))
module = importlib.util.module_from_spec(spec)
spec.loader.exec_module(module)

class DeploymentStackTest(unittest.TestCase):
    def test_launch_memory_changes_hosts_only(self):
        stack = {'vms': {f'nico-local-dpf-{role}-{n}': {'memory_mib': memory}
                        for n in range(1, 4) for role, memory in [('host', 32768), ('dpu', 12288)]}}
        result = module.launch(stack, 8192)
        for n in range(1, 4):
            self.assertEqual(result['vms'][f'nico-local-dpf-host-{n}']['memory_mib'], 8192)
            self.assertEqual(result['vms'][f'nico-local-dpf-dpu-{n}']['memory_mib'], 12288)
        self.assertEqual(module.launch(stack, 0), stack)
        self.assertEqual(stack['vms']['nico-local-dpf-host-1']['memory_mib'], 32768)
        with self.assertRaises(ValueError):
            module.launch(stack, 1024)

    def test_launch_corrects_only_legacy_core_endpoint_without_changing_receipt(self):
        for endpoint in ['https://carbide-api.forge.:1079', 'https://carbide-api.forge.', 'https://custom.example:1079']:
            with self.subTest(endpoint=endpoint):
                stack = {'vms': {'dpu': {'env': {'NICO_CORE_API': {'value': endpoint}}}}}
                original = copy.deepcopy(stack)
                result = module.launch(stack, 0)
                expected = 'https://carbide-api.forge.' if endpoint == 'https://carbide-api.forge.:1079' else endpoint
                self.assertEqual(result['vms']['dpu']['env']['NICO_CORE_API']['value'], expected)
                self.assertEqual(stack, original)
                self.assertEqual(module.launch(result, 0), result)

    def setUp(self):
        self.stack = {'version': '0.6', 'name': 'lab', 'devices': {
            'nic': {'build': '/source/nic', 'parameters': {'mode': 'native'}}},
            'vms': {'host': {'image': {'tag': 'host:v1', 'build': {'path': '/host'}},
                             'devices': {'nic': {'source': 'nic', 'port': 'host'}}}}}
        self.device = {'name': 'lab/nic', 'stack': 'lab', 'phase': 'ready',
                       'build': '/source/nic', 'parameters': {'mode': 'native'},
                       'image_digest': 'sha256:' + 'a' * 64}

    def test_pins_packages_and_preserves_topology(self):
        original = copy.deepcopy(self.stack)
        result = module.render(self.stack, [self.device], 'localhost:5000/lab')
        self.assertEqual(self.stack, original)
        self.assertEqual(result['devices']['nic'], {'image': 'localhost:5000/lab/devices/nic@sha256:' + 'a' * 64,
                                                    'parameters': {'mode': 'native'}})
        self.assertEqual(result['vms']['host']['image'], 'host:v1')
        self.assertEqual(result['vms']['host']['devices'], original['vms']['host']['devices'])

    def test_launch_translates_legacy_receipt_without_builds(self):
        stack = {'vms': {'host': {'image': {'tag': 'host:v1'}}}}
        self.assertEqual(module.launch(stack, 0)['vms']['host']['image'], 'host:v1')
        self.assertEqual(stack['vms']['host']['image'], {'tag': 'host:v1'})
        for image in ({'tag': 'host:v1', 'build': {}}, {'tag': ''}, {'unknown': 'host:v1'}):
            with self.assertRaises(ValueError):
                module.launch({'vms': {'host': {'image': image}}}, 0)

    def test_rejects_missing_stale_or_unbuilt_devices(self):
        for field, value in [('stack', 'other'), ('phase', 'deleting'), ('build', '/old'),
                             ('parameters', {}), ('image_digest', ''), ('image_digest', 'latest')]:
            with self.subTest(field=field):
                device = dict(self.device, **{field: value})
                with self.assertRaises(ValueError):
                    module.render(self.stack, [device], 'localhost:5000/lab')
        with self.assertRaises(ValueError):
            module.render(self.stack, [], 'localhost:5000/lab')

    def test_normalizes_build_paths(self):
        self.stack['devices']['nic']['build'] = '/source/example/../nic'
        module.render(self.stack, [self.device], 'localhost:5000/lab')

    def test_deploy_check_rejects_changes_without_running_tools(self):
        with tempfile.TemporaryDirectory() as directory:
            source = Path(directory) / 'vm.yaml'
            target = Path(directory) / 'deploy-vm.yaml'
            source.write_text(yaml.safe_dump(self.stack))
            target.with_suffix('.source.sha256').write_text(hashlib.sha256(source.read_bytes()).hexdigest())
            prepared = module.render(self.stack, [self.device], 'localhost:5000/lab')
            target.write_text(yaml.safe_dump(prepared))
            with patch.object(sys, 'argv', ['deployment_stack.py', 'check', str(source), str(target)]), \
                 patch.object(module.subprocess, 'check_output', side_effect=AssertionError('deployment must not run tools')):
                module.main()
                prepared['devices']['nic']['build'] = '/source/nic'
                target.write_text(yaml.safe_dump(prepared))
                with self.assertRaises(ValueError):
                    module.main()
                source.write_text(source.read_text() + '\n# changed\n')
                with self.assertRaises(ValueError):
                    module.main()

if __name__ == '__main__':
    unittest.main()
