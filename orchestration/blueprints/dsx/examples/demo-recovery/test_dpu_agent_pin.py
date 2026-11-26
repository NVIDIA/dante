# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Exercise the shipped DPF verifier's image checks against Kubernetes responses."""
from pathlib import Path
import importlib.util
import json
import os
import shutil
import subprocess
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[4]
SCRIPT = ROOT / 'src/dante/pkg/dsx/nico_vm/assets/reference/examples/nico-local-dpf/verify-dpf.sh'
SELECTOR = ROOT / 'src/dante/pkg/dsx/nico_dpf/assets/dpu/ready-service-nodes.jq'
ADAPTER = ROOT / 'src/dante/pkg/dsx/nico_vm/assets/adapter/configure.py'


class AgentImagePinTests(unittest.TestCase):
    def verify(self, agent_tag, expected_tag=None, missing_agent=False, unready_agent=False):
        items = []
        for image in ['forge-dpu-agent', 'forge-dhcp-server', 'carbide-fmds', 'otelcol-contrib']:
            for number in range(3):
                if missing_agent and image == 'forge-dpu-agent' and number == 2:
                    continue
                tag = agent_tag if image == 'forge-dpu-agent' else 'nico-local'
                ready = not (unready_agent and image == 'forge-dpu-agent' and number == 2)
                items.append({'metadata': {}, 'spec': {'nodeName': f'node-{number}',
                    'containers': [{'name': image, 'image': f'registry.invalid/nico/{image}:{tag}'}]},
                    'status': {'phase': 'Running', 'conditions': [{'type': 'Ready', 'status': 'True'}],
                               'containerStatuses': [{'name': image, 'ready': ready}]}})
        with tempfile.TemporaryDirectory() as temporary:
            directory = Path(temporary)
            shutil.copy2(SCRIPT, directory / SCRIPT.name)
            spec = importlib.util.spec_from_file_location('dpf_configure', ADAPTER)
            adapter = importlib.util.module_from_spec(spec)
            spec.loader.exec_module(adapter)
            adapter.configure_service_verifier(directory)
            script = (directory / SCRIPT.name).read_text()
            checks = script[script.index('expected_images='):script.index('\nagent_pods=')]
            (directory / 'dpu').mkdir()
            shutil.copy2(SELECTOR, directory / 'dpu/ready-service-nodes.jq')
            fixture = directory / 'pods.json'
            fixture.write_text(json.dumps({'items': items}))
            env = dict(os.environ, example_dir=str(directory), FIXTURE=str(fixture),
                       NICO_LOCAL_HOST_COUNT='3', DANTE_DPF_IMAGE_TAG='nico-local', wait_seconds='2')
            env.pop('NICO_LOCAL_DPU_AGENT_TAG', None)
            if expected_tag is not None:
                env['NICO_LOCAL_DPU_AGENT_TAG'] = expected_tag
            return subprocess.run(['sh', '-c', 'set -eu\ndpu_kube() { cat "$FIXTURE"; }\nsleep() { command sleep 0.02; }\n'+checks],
                                  env=env, capture_output=True, text=True, timeout=10)

    def test_default_release_is_still_required_by_default(self):
        self.assertEqual(self.verify('nico-local').returncode, 0)

    def test_declared_agent_release_can_differ_from_other_services(self):
        self.assertEqual(self.verify('release-a', 'release-a').returncode, 0)

    def test_unexpected_agent_release_is_rejected(self):
        self.assertNotEqual(self.verify('release-b', 'release-a').returncode, 0)

    def test_all_nodes_and_all_containers_must_still_be_ready(self):
        self.assertNotEqual(self.verify('release-a', 'release-a', missing_agent=True).returncode, 0)
        self.assertNotEqual(self.verify('release-a', 'release-a', unready_agent=True).returncode, 0)


if __name__ == '__main__':
    unittest.main()
