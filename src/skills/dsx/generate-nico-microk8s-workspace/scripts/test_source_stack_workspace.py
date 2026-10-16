# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path
import yaml

SCRIPT = Path(__file__).with_name('generate_workspace.py')
REPO = SCRIPT.resolve().parents[5]


class SourceStackTests(unittest.TestCase):
    def generate(self, root, extra=()):
        dataset = root/'input.yaml'
        dataset.write_text('racks: []\n')
        return subprocess.run([sys.executable, str(SCRIPT), '--source-stack',
            '--dante-repo', str(REPO), '--output', str(root/'workspace'),
            '--workspace-name', 'source-test', '--target-host', 'spark-test', '--remote-user', 'lab',
            '--repository', 'https://github.com/example/infra-controller.git',
            '--revision', 'a'*40, '--git-sha', 'a'*40,
            '--source-stack-stratum-revision', 'b'*40, '--source-stack-rms-revision', 'c'*40,
            '--source-stack-dataset', str(dataset), *extra], capture_output=True, text=True)

    def test_sequence_and_remote_build_scope(self):
        with tempfile.TemporaryDirectory() as directory:
            root=Path(directory)
            result=self.generate(root)
            self.assertEqual(result.returncode,0,result.stderr)
            p=root/'workspace'
            files=sorted(p.glob('*.yaml'))
            self.assertEqual(len(files),4) # three workflows and the equipment dataset
            deploy=yaml.safe_load((p/'dante-deploy-nico-microk8s.yaml').read_text())
            tasks=deploy['tasks']
            self.assertEqual(set(tasks),{'deploy-nico','build-nico-vm-images','build-nico-vm-runtime','deploy-rms','deploy-stratum-sim'})
            steps=deploy['workflows']['deploy-nico-microk8s']
            self.assertEqual([x if isinstance(x,str) else x['name'] for x in steps],['deploy-nico','build-nico-vm-images','build-nico-vm-runtime','deploy-rms','deploy-stratum-sim','deploy-nico'])
            self.assertEqual(steps[0]['config']['stop_after'],'install-nico-vm-prereqs')
            self.assertEqual(steps[-1]['config']['stop_after'],'')
            self.assertFalse(tasks['build-nico-vm-images']['local'])
            self.assertFalse(tasks['build-nico-vm-runtime']['local'])
            self.assertTrue(tasks['build-nico-vm-images']['build_support_images'])
            self.assertEqual(tasks['deploy-stratum-sim']['endpoint_mode'], 'pod-ports')
            self.assertNotIn('tor_admin_attachment', tasks['deploy-nico']['deploy-nico-vms']['dpf'])
            self.assertEqual(tasks['deploy-nico']['exercise-nico-machine-flow']['discovery_timeout_seconds'], 1800)
            lab = tasks['deploy-nico']['prepare-nico-lab-config']
            self.assertEqual(lab['metallb_internal_range'], '192.168.51.200-192.168.51.220')
            self.assertEqual(lab['metallb_external_range'], '192.168.51.221-192.168.51.230')
            # The existing standalone disk builder records chart version 1.0.0.
            # The published service charts and deployment binding must agree.
            self.assertEqual(tasks['deploy-nico']['build-nico-images']['dpf']['chart_version'], '1.0.0')
            self.assertEqual(tasks['deploy-nico']['prepare-nico-dpf']['dpf']['chart_version'], '1.0.0')
            self.assertEqual(tasks['build-nico-vm-images']['working_directory'],tasks['deploy-nico']['install-nico-vm-prereqs']['working_directory'])
            self.assertEqual(tasks['deploy-nico']['deploy-nico-prerequisites']['environment']['NICO_SKIP_DPF'],'false')
            self.assertEqual(deploy['global']['image_registry'],{})
            self.assertEqual(tasks['deploy-nico']['build-nico-images']['image_registry'],{})
            self.assertTrue(tasks['deploy-nico']['deploy-nico-microk8s']['install_if_missing'])
            self.assertFalse(tasks['deploy-nico']['analyze-nico-run'].get('skip', False))
            self.assertTrue(tasks['deploy-nico']['analyze-nico-run']['include_metrics'])
            self.assertEqual(deploy['global']['block_on_exit'],'always')
            self.assertTrue(deploy['global']['visualizer']['enabled'])
            self.assertEqual(deploy['global']['visualizer']['host'], '0.0.0.0')
            self.assertEqual((p/'.env').stat().st_mode & 0o777,0o600)
            self.assertEqual((p/'equipment.yaml').read_bytes(),(root/'input.yaml').read_bytes())
            env=p/'.env';env.write_text('SSH_USER=retained\nSSH_PASSWORD=\n')
            result=self.generate(root,('--force',))
            self.assertEqual(result.returncode,0,result.stderr)
            self.assertIn('retained',env.read_text())
            result=self.generate(root)
            self.assertNotEqual(result.returncode,0)
            self.assertIn('refusing to overwrite',result.stderr)

    def test_invalid_profile_combinations_leave_no_workspace(self):
        for flags in [('--full-stack',),('--no-vm-lifecycle',),('--dpf-host-arch','amd64'),('--source-stack-rms-revision','main')]:
            with self.subTest(flags=flags),tempfile.TemporaryDirectory() as directory:
                root=Path(directory)
                result=self.generate(root,flags)
                self.assertNotEqual(result.returncode,0)
                self.assertFalse((root/'workspace').exists())


if __name__=='__main__': unittest.main()
