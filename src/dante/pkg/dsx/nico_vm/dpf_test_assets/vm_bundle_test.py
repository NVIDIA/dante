# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
import copy
import importlib.util
import io
import json
import os
import shutil
from pathlib import Path
import sys
import tarfile
import tempfile
import unittest
from unittest.mock import patch

sys.dont_write_bytecode = True
spec = importlib.util.spec_from_file_location('vm_bundle', Path(sys.argv.pop(1)))
bundle = importlib.util.module_from_spec(spec)
spec.loader.exec_module(bundle)
snapshot_archive = Path(sys.argv.pop(1)) if len(sys.argv) > 1 else None


class BundleTest(unittest.TestCase):
    def manifest(self):
        ref = 'localhost:5000/test/item@sha256:' + 'a' * 64
        return {'schema': bundle.SCHEMA, 'architecture': 'arm64',
                'disks': dict.fromkeys(bundle.DISKS, ref),
                'devices': {f'{kind}-{n}': ref for kind in ('mlx5nic', 'board-power') for n in (1, 2, 3)},
                'containers': {'bmc-mock:v1': ref}, 'firmware': dict.fromkeys(['nico-local-dpf-tor.fd'] + [f'nico-local-dpf-{role}-{n}.fd' for role in ('host', 'dpu', 'host-bmc', 'dpu-bmc') for n in (1, 2, 3)], 'sha256:' + 'b' * 64)}

    def test_manifest_requires_complete_pinned_set(self):
        original = self.manifest()
        bundle.validate_manifest(original)
        bundle.validate_manifest(dict(original, architecture='amd64'))
        with self.assertRaises(ValueError):
            bundle.validate_manifest(dict(original, architecture='riscv64'))
        with self.assertRaisesRegex(ValueError, 'repository BFB mode only'):
            bundle.validate_manifest(dict(original, config={'bfb_mode': 'stock-rshim'}))
        self.assertEqual(bundle.disk_tags('amd64')['bmc'], 'nico-local/bmc-x86_64')
        self.assertEqual(bundle.disk_tags('amd64')['dpu-os'], bundle.DISKS['dpu-os'])
        for group in ('disks', 'devices', 'containers', 'firmware'):
            with self.subTest(group=group):
                value = copy.deepcopy(original)
                value[group] = {}
                with self.assertRaises(ValueError):
                    bundle.validate_manifest(value)
        for group in ('disks', 'devices', 'containers'):
            value = copy.deepcopy(original)
            value[group][next(iter(value[group]))] = 'localhost:5000/test/item:latest'
            with self.assertRaises(ValueError):
                bundle.validate_manifest(value)
        for bad in ('../outside', '/absolute'):
            value = copy.deepcopy(original)
            value['firmware'] = {bad: 'sha256:' + 'b' * 64}
            with self.assertRaises(ValueError):
                bundle.validate_manifest(value)

    def test_layout_round_trip_and_corruption(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            payload = root / 'payload'
            payload.mkdir()
            (payload / 'bundle.json').write_text(json.dumps(self.manifest()))
            (payload / 'helper').write_bytes(b'ELF fixture')
            (payload / 'helper').chmod(0o755)
            bundle.write_layout(payload, root / 'oci')
            bundle.unpack_layout(root / 'oci', root / 'restored')
            self.assertEqual((root / 'restored/helper').read_bytes(), b'ELF fixture')
            self.assertEqual((root / 'restored/helper').stat().st_mode & 0o777, 0o755)
            index = json.loads((root / 'oci/index.json').read_text())
            descriptor = index['manifests'][0]
            path = root / 'oci/blobs/sha256' / descriptor['digest'].split(':')[1]
            path.write_text('corrupted')
            with self.assertRaises(ValueError):
                bundle.unpack_layout(root / 'oci', root / 'bad')

    def test_archive_rejects_traversal_links_and_duplicates(self):
        for name, symlink, duplicate in [('../escape', False, False), ('/escape', False, False),
                                         ('link', True, False), ('file', False, True)]:
            with self.subTest(name=name), tempfile.TemporaryDirectory() as tmp:
                root = Path(tmp)
                payload = root / 'payload'
                payload.mkdir()
                (payload / 'file').write_text('fixture')
                layout = root / 'oci'
                bundle.write_layout(payload, layout)
                index = json.loads((layout / 'index.json').read_text())
                manifest = json.loads(bundle.read_blob(layout, index['manifests'][0]).read_text())
                stream = io.BytesIO()
                with tarfile.open(fileobj=stream, mode='w') as archive:
                    for _ in range(2 if duplicate else 1):
                        info = tarfile.TarInfo(name)
                        if symlink:
                            info.type, info.linkname = tarfile.SYMTYPE, '/tmp/outside'
                        archive.addfile(info, io.BytesIO())
                manifest['layers'] = [bundle.blob(layout, stream.getvalue())]
                index['manifests'] = [bundle.blob(layout, json.dumps(manifest).encode())]
                (layout / 'index.json').write_text(json.dumps(index))
                with self.assertRaises(ValueError):
                    bundle.unpack_layout(layout, root / 'restored')

    def test_refuse_replacing_existing_runtime_before_pulls(self):
        with tempfile.TemporaryDirectory() as tmp:
            working = Path(tmp)
            runtime = working / 'dpf/runtime'
            runtime.mkdir(parents=True)
            (runtime / 'live-state').write_text('unchanged')
            with patch.object(bundle, 'resolve', return_value='registry.test/bundle@sha256:' + 'a' * 64), \
                 patch.object(bundle, 'copy_oci') as copy_oci:
                with self.assertRaises(ValueError):
                    bundle.restore(working, 'registry.test/bundle:v1', False, {})
                copy_oci.assert_not_called()
            self.assertEqual((runtime / 'live-state').read_text(), 'unchanged')

    def test_stock_mode_is_rejected_before_restore_creates_state(self):
        with tempfile.TemporaryDirectory() as tmp, patch.object(bundle, 'resolve') as resolve:
            working = Path(tmp)
            with self.assertRaisesRegex(ValueError, 'requested BFB mode'):
                bundle.restore(working, 'registry.test/bundle:v1', False, {'bfb_mode': 'stock-rshim'})
            resolve.assert_not_called()
            self.assertFalse((working / 'dpf').exists())

    @unittest.skipIf(snapshot_archive is None, 'embedded snapshot supplied by Go test')
    def test_fresh_restore_regenerates_host_paths_without_building(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            payload = root / 'payload'
            payload.mkdir()
            snapshot = payload / 'snapshot'
            snapshot.mkdir()
            with tarfile.open(snapshot_archive) as archive:
                archive.extractall(snapshot, filter='data')
            artifacts = bundle.load_module(Path(bundle.__file__).with_name('runtime_artifacts.py'))
            for name in artifacts.REQUIRED:
                if name.split('/')[0] in bundle.OUTPUTS:
                    output = payload / 'outputs' / name
                    output.parent.mkdir(parents=True, exist_ok=True)
                    output.write_bytes(b'built fixture')
            (payload / 'scout').write_bytes(b'built scout')
            manifest = self.manifest()
            manifest['firmware'] = {}
            for name in ['nico-local-dpf-tor'] + [f'nico-local-dpf-{role}-{n}' for n in (1, 2, 3) for role in ('host', 'dpu', 'host-bmc', 'dpu-bmc')]:
                target = payload / 'firmware' / (name + '.fd')
                target.parent.mkdir(exist_ok=True)
                target.write_bytes(b'built firmware')
                manifest['firmware'][target.name] = bundle.sha(target)
            working = root / 'fresh-host/workspace'
            (working / 'dpf').mkdir(parents=True)
            requested = dict(working_directory=str(working), source_path=str(root / 'nico'),
                kubeconfig_path='/home/test/.kube/config', kubectl_path='/snap/microk8s/current/kubectl',
                registry='127.0.0.1:5000/test', image_tag='example-v1', chart_version='1.0.0',
                scout_binary_path=str(working / 'dpf/runtime/scout'), cni_artifacts_directory='',
                host_pxe_artifact_image='127.0.0.1:5000/test/boot-artifacts-x86_64:example-v1',
                pxe_artifact_base_image='127.0.0.1:5000/test/nico:example-v1', pod_cidr='10.42.0.0/16')
            manifest['config'] = requested
            (payload / 'bundle.json').write_text(json.dumps(manifest))
            bundle.write_layout(payload, root / 'fixture-oci')
            calls = []
            def transfer(source, destination, *args):
                calls.append((source, destination))
                if destination.startswith('oci:'):
                    shutil.copytree(root / 'fixture-oci', Path(destination[4:]))
            pinned = 'registry.test/bundle@sha256:' + 'a' * 64
            with patch.object(bundle, 'resolve', return_value=pinned), \
                 patch.object(bundle, 'copy_oci', side_effect=transfer), \
                 patch.object(bundle, 'run', return_value='') as commands, \
                 patch.object(bundle.platform, 'machine', return_value='aarch64'):
                bundle.restore(working, 'registry.test/bundle:v1', False, requested)
                first_calls = list(commands.call_args_list)
                bundle.restore(working, 'registry.test/bundle:v1', False, requested)
                self.assertEqual(commands.call_args_list, first_calls)
            runtime = working / 'dpf/runtime'
            self.assertEqual(json.loads((runtime / 'config.json').read_text())['bfb_mode'], 'repository')
            artifacts.main('check', runtime)
            bundle.load_module(Path(bundle.__file__).with_name('bind_deployment.py')).bind(runtime, requested)
            self.assertEqual(len([c for c in first_calls if 'pull' in c.args]), 6)
            self.assertFalse(any('build' in c.args for c in first_calls))
            import yaml
            stack = yaml.safe_load((runtime / 'source/examples/nico-local-dpf/deploy-vm.yaml').read_text())
            self.assertEqual(len(stack['vms']), 13)
            for machine in stack['vms'].values():
                self.assertTrue(Path(machine['firmware']).is_file())
                self.assertIsInstance(machine['image'], str)
            for device in stack['devices'].values():
                self.assertNotIn('build', device)
                self.assertIn('@sha256:', device['image'])
            self.assertFalse((runtime / '.bundle-incomplete').exists())

    @unittest.skipIf(snapshot_archive is None, 'embedded snapshot supplied by Go test')
    def test_publication_includes_complete_set_and_excludes_live_state(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            working = root / 'working'
            runtime = working / 'dpf/runtime'
            runtime.mkdir(parents=True)
            snapshot = root / 'snapshot'
            snapshot.mkdir()
            with tarfile.open(snapshot_archive) as archive:
                archive.extractall(snapshot, filter='data')
            config = dict(working_directory=str(working), source_path=str(root / 'nico'),
                bfb_mode='repository',
                kubeconfig_path='/home/test/.kube/config', kubectl_path='/snap/microk8s/current/kubectl',
                registry='127.0.0.1:5000/test', image_tag='example-v1', chart_version='1.0.0',
                scout_binary_path=str(root / 'scout'), cni_artifacts_directory='',
                host_pxe_artifact_image='127.0.0.1:5000/test/boot-artifacts-x86_64:example-v1',
                pxe_artifact_base_image='127.0.0.1:5000/test/nico:example-v1', pod_cidr='10.42.0.0/16')
            (root / 'scout').write_bytes(b'built scout')
            with patch.object(bundle.platform, 'machine', return_value='aarch64'):
                bundle.load_module(snapshot / 'dante/configure.py').prepare(runtime, snapshot, config)
            for name in bundle.OUTPUTS:
                (runtime / name).resolve().mkdir(parents=True, exist_ok=True)
            (runtime / '.dante-owned').write_text(str(runtime))
            (runtime / 'private.key').write_text('must not be published')
            (runtime / 'environment').write_text('must not be published')
            import yaml
            source = runtime / 'source/examples/nico-local-dpf/vm.yaml'
            stack = yaml.safe_load(source.read_text())
            manifest = self.manifest()
            for name, item in stack['devices'].items():
                item.pop('build', None)
                item['image'] = manifest['devices'][name]
            for name, item in stack['vms'].items():
                firmware = root / (name + '.fd')
                firmware.write_bytes(b'firmware')
                item['firmware'] = str(firmware)
            source.with_name('deploy-vm.yaml').write_text(yaml.safe_dump(stack))
            source.with_name('deploy-vm.source.sha256').write_text(bundle.sha(source))
            artifacts = bundle.load_module(Path(bundle.__file__).with_name('runtime_artifacts.py'))
            for name in artifacts.REQUIRED:
                target = runtime / name
                if not target.exists():
                    target.parent.mkdir(parents=True, exist_ok=True)
                    target.write_bytes(b'built fixture')
            artifacts.main('record', runtime)
            captured = root / 'published'
            def transfer(src, dst, *args):
                if src.startswith('oci:'):
                    bundle.unpack_layout(Path(src[4:]), captured)
            pinned = 'registry.test/artifact@sha256:' + 'a' * 64
            def vm_command(*args):
                if 'inspect' in args:
                    return json.dumps({'manifest_digest': 'sha256:' + 'a' * 64, 'vm_hash': 'sha256:' + 'b' * 64, 'arch': 'aarch64'})
                return 'sha256:' + 'a' * 64
            with patch.object(bundle, 'copy_oci', side_effect=transfer), \
                 patch.object(bundle, 'resolve', return_value=pinned), \
                 patch.object(bundle, 'run', side_effect=vm_command) as commands, \
                 patch.object(bundle.platform, 'machine', return_value='aarch64'):
                bundle.publish(working, 'registry.test/bundle:v1', False)
            published = json.loads((captured / 'bundle.json').read_text())
            bundle.validate_manifest(published)
            self.assertEqual(len(published['containers']), 5)
            self.assertEqual(len(commands.call_args_list), 12)
            self.assertFalse(list(captured.rglob('private.key')))
            self.assertFalse(list(captured.rglob('environment')))
            self.assertEqual((captured / 'scout').read_bytes(), b'built scout')

    @unittest.skipUnless(os.environ.get('DANTE_BUNDLE_TEST_REGISTRY'), 'requires an explicit disposable registry reference')
    def test_real_registry_round_trip(self):
        reference = os.environ['DANTE_BUNDLE_TEST_REGISTRY']
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            payload = root / 'payload'
            payload.mkdir()
            (payload / 'bundle.json').write_text(json.dumps(self.manifest()))
            (payload / 'helper').write_bytes(b'registry round trip')
            bundle.write_layout(payload, root / 'oci')
            bundle.copy_oci('oci:' + str(root / 'oci'), 'docker://' + reference, False, True)
            pinned = bundle.resolve(reference, True)
            self.assertIn('@sha256:', pinned)
            bundle.copy_oci('docker://' + pinned, 'oci:' + str(root / 'pulled'), True, False)
            bundle.unpack_layout(root / 'pulled', root / 'restored')
            self.assertEqual((root / 'restored/helper').read_bytes(), b'registry round trip')

    def test_publication_refuses_activated_runtime(self):
        with tempfile.TemporaryDirectory() as tmp:
            working = Path(tmp)
            runtime = working / 'dpf/runtime'
            runtime.mkdir(parents=True)
            (runtime / '.dante-owned').write_text(str(runtime))
            (runtime / 'activated').touch()
            with patch.object(bundle, 'run') as commands:
                with self.assertRaisesRegex(ValueError, 'inactive'):
                    bundle.publish(working, 'registry.test/bundle:v1', False)
                commands.assert_not_called()

    def test_repository_retains_registry_port(self):
        self.assertEqual(bundle.repository('localhost:5000/nico/bundle:v1'), 'localhost:5000/nico/bundle')
        self.assertEqual(bundle.repository('localhost:5000/nico/bundle@sha256:' + 'a' * 64), 'localhost:5000/nico/bundle')
        for ref in ('registry.test/bundle', 'https://registry.test/bundle:v1', '-x'):
            with self.assertRaises(ValueError):
                bundle.repository(ref)


if __name__ == '__main__':
    unittest.main()
