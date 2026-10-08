# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
import importlib.util
import io
import json
from pathlib import Path
import sys
import tarfile
import tempfile
import unittest
from unittest import mock

import yaml

sys.dont_write_bytecode = True
sys.path.insert(0, str(Path(sys.argv.pop(1)).resolve()))
spec = importlib.util.spec_from_file_location('publisher', Path(sys.path[0]) / 'publish-runtime.py')
publisher = importlib.util.module_from_spec(spec)
spec.loader.exec_module(publisher)


class RuntimePublicationTests(unittest.TestCase):
    def setUp(self):
        self.directory = tempfile.TemporaryDirectory()
        self.addCleanup(self.directory.cleanup)
        self.runtime = Path(self.directory.name) / 'runtime'
        self.runtime.mkdir()
        for name in publisher.runtime_artifacts.REQUIRED + ('cni/cni-image.tar.gz',):
            path = self.runtime / name
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_bytes(b'artifact\n')
        self.config = {'registry': '127.0.0.1:5000/dsx-build', 'image_tag': 'a'*40,
                       'pxe_artifact_base_image': '127.0.0.1:5000/dsx-build/nico:' + 'a'*40}
        (self.runtime/'config.json').write_text(json.dumps(self.config))
        (self.runtime/'snapshot').write_text('/builder/snapshots/' + 'b'*64)
        (self.runtime/'cni/cni-cluster.ref').write_text('192.168.50.250:32000/dsx-build/nico-local-ovs-cni@sha256:'+'c'*64)
        self.firmware = Path(self.directory.name)/'host.fd'
        self.firmware.write_bytes(b'firmware')
        self.stack = {'name':'nico-local-dpf', 'devices': {'mlx5nic-1': {'image':'local@sha256:'+'c'*64}},
                      'vms': {'host-1': {'image':'nico-local-dpf/host', 'firmware':str(self.firmware)}}}
        (self.runtime/'source/examples/nico-local-dpf/deploy-vm.yaml').write_text(yaml.safe_dump(self.stack))
        self.images = [{'image':name,'destination':'nvcr.io/org/team/image-'+str(i)+':test'} for i,name in enumerate(
            ['nico-local-dpf/host','nico-local-dpf/host-os','nico-local-dpf/dpu-os'])]
        self.devices = [{'name':'nico-local-dpf/mlx5nic-1','stack':'nico-local-dpf','phase':'ready','image_digest':'sha256:'+'d'*64}]
        self.record()

    def record(self):
        publisher.runtime_artifacts.main('record', self.runtime)

    def prepare(self):
        return publisher.prepare(self.runtime,self.images,'nvcr.io/org/team/nico-dpf-runtime:test',self.devices)

    def test_complete_portable_archive_excludes_deployment_identity(self):
        (self.runtime/'environment').write_text('SECRET=do-not-publish\n')
        (self.runtime/'backups').mkdir()
        (self.runtime/'backups/token').write_text('do-not-publish')
        metadata, payload = self.prepare()
        self.assertEqual(metadata['containers']['cni']['source'], '127.0.0.1:5000/dsx-build/nico-local-ovs-cni@sha256:'+'c'*64)
        first = publisher.archive(metadata,payload)
        self.assertEqual(first, publisher.archive(metadata,payload))
        with tarfile.open(fileobj=io.BytesIO(first)) as archive:
            names=set(archive.getnames())
            self.assertIn('boot-artifacts/dpu-installer-template.img', names)
            self.assertIn('cni/cni-image.tar.gz', names)
            self.assertNotIn('config.json',names)
            self.assertNotIn('environment',names)
            self.assertFalse(any(x.startswith(('source/','backups/')) for x in names))
            descriptor=json.load(archive.extractfile('runtime.json'))
            self.assertEqual(descriptor['snapshot_sha256'],'b'*64)
            self.assertNotIn(str(self.runtime),json.dumps(descriptor))

    def test_missing_blank_host_is_rejected_before_publication(self):
        self.images=self.images[1:]
        with self.assertRaisesRegex(ValueError,'omits runtime images.*nico-local-dpf/host'):
            self.prepare()

    def test_tampered_and_missing_payload_fail(self):
        (self.runtime/'bin/bmc-proxy').write_bytes(b'changed')
        with self.assertRaisesRegex(ValueError,'runtime artifacts changed'):
            self.prepare()
        self.record()
        (self.runtime/'cni/cni-image.tar.gz').unlink()
        with self.assertRaisesRegex(ValueError,'missing runtime payload'):
            self.prepare()

    def test_active_workspace_and_missing_device_are_not_publishable(self):
        (self.runtime/'activated').touch()
        with self.assertRaisesRegex(ValueError,'inactive build workspace'):
            self.prepare()
        (self.runtime/'activated').unlink()
        self.devices=[]
        with self.assertRaisesRegex(ValueError,'device package is not ready'):
            self.prepare()

    def test_missing_firmware_is_not_an_external_deployment_dependency(self):
        self.firmware.unlink()
        with self.assertRaisesRegex(ValueError,'missing runtime payload'):
            self.prepare()

    def test_auth_failure_is_not_a_registry_cache_miss(self):
        with mock.patch.object(publisher.subprocess,'run',return_value=mock.Mock(returncode=1,stderr='401 unauthorized')):
            with self.assertRaisesRegex(ValueError,'cannot inspect'):
                publisher.manifest('nvcr.io/org/team/runtime:v1')

    def test_oras_missing_destination_is_a_cache_miss(self):
        error = 'Error response from registry: failed to fetch the content of "nvcr.io/org/team/runtime:v1": nvcr.io/org/team/runtime:v1: not found\n'
        with mock.patch.object(publisher.subprocess, 'run', return_value=mock.Mock(returncode=1, stderr=error)):
            self.assertIsNone(publisher.manifest('nvcr.io/org/team/runtime:v1'))

    def test_container_conflict_never_overwrites_existing_tag(self):
        with mock.patch.object(publisher,'manifest',return_value={}), mock.patch.object(publisher,'resolve',return_value='sha256:'+'f'*64), mock.patch.object(publisher.subprocess,'run') as run:
            with self.assertRaisesRegex(ValueError,'refusing to replace'):
                publisher.ensure_container({'reference':'nvcr.io/org/team/pxe:v1','digest':'sha256:'+'c'*64})
            run.assert_not_called()

    def test_publication_reports_complete_only_after_all_artifacts(self):
        request = {'vm_binary_path': '/bin/vm', 'state_directory': '/state',
                   'runtime_directory': str(self.runtime), 'images': self.images,
                   'runtime_destination': 'nvcr.io/org/team/nico-dpf-runtime:test'}
        output = Path(self.directory.name) / 'report.json'
        with mock.patch.object(publisher, 'command', side_effect=lambda *args: json.dumps(self.devices) if args[0] == '/bin/vm' else 'sha256:'+'d'*64), \
             mock.patch.object(publisher.subprocess, 'check_output', return_value=b'manifest'), \
             mock.patch.object(publisher.subprocess, 'run') as run, \
             mock.patch.object(publisher, 'resolve', return_value='sha256:'+'d'*64), \
             mock.patch.object(publisher, 'manifest', return_value=None), \
             mock.patch.object(publisher, 'ensure_container'):
            publisher.publish(request, output)
            report = json.loads(output.read_text())
            self.assertTrue(report['complete'])
            self.assertEqual(len(report['artifacts']), 9)
            self.assertEqual(report['artifacts'][-1]['kind'], 'runtime')
            self.assertTrue(any(call.args[0][:2] == ['oras', 'push'] for call in run.call_args_list))
            output.unlink()
            run.side_effect = RuntimeError('registry unavailable')
            with self.assertRaisesRegex(RuntimeError, 'registry unavailable'):
                publisher.publish(request, output)
            self.assertFalse(output.exists())

    def test_pinned_source_container_reference_survives_copy(self):
        item={'source':'127.0.0.1:5000/repo/cni@sha256:'+'c'*64,'reference':'nvcr.io/org/team/cni:v1','digest':'sha256:'+'c'*64}
        with mock.patch.object(publisher,'manifest',return_value=None), mock.patch.object(publisher,'resolve',return_value=item['digest']), mock.patch.object(publisher.subprocess,'run') as run:
            publisher.ensure_container(item)
            self.assertIn('docker://'+item['source'],run.call_args.args[0])


if __name__=='__main__':unittest.main()
