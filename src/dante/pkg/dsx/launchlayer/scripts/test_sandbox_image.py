#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
import functools
import hashlib
import http.server
import importlib.util
import io
import json
from pathlib import Path
import sys
import tarfile
import tempfile
import threading
import tomllib
import unittest
from unittest import mock

sys.dont_write_bytecode = True
spec = importlib.util.spec_from_file_location('sandbox_image', Path(__file__).with_name('sandbox_image.py'))
sandbox = importlib.util.module_from_spec(spec)
spec.loader.exec_module(sandbox)
IMAGE = 'nvcr.io/org/team/pause:3.10.2'


def oci_archive(path, architecture='arm64', image=IMAGE, corrupt=False):
    files = {}
    def blob(value):
        data = json.dumps(value).encode()
        digest = hashlib.sha256(data).hexdigest()
        files['blobs/sha256/' + digest] = data
        return {'mediaType': 'application/vnd.oci.image.manifest.v1+json', 'digest': 'sha256:' + digest, 'size': len(data)}
    config = blob({'architecture': architecture, 'os': 'linux'})
    manifest = blob({'schemaVersion': 2, 'config': config, 'layers': []})
    if corrupt:
        files['blobs/sha256/' + config['digest'][7:]] = b'X' * config['size']
    manifest['annotations'] = {'org.opencontainers.image.ref.name': image}
    files['index.json'] = json.dumps({'schemaVersion': 2, 'manifests': [manifest]}).encode()
    files['oci-layout'] = b'{"imageLayoutVersion":"1.0.0"}'
    with tarfile.open(path, 'w') as output:
        for name, data in files.items():
            info = tarfile.TarInfo(name)
            info.size = len(data)
            output.addfile(info, io.BytesIO(data))
    return hashlib.sha256(path.read_bytes()).hexdigest()


class QuietHandler(http.server.SimpleHTTPRequestHandler):
    def log_message(self, *args):
        pass
    def do_GET(self):
        if self.path == '/redirect':
            self.send_response(302)
            self.send_header('Location', '/pause.oci.tar')
            self.end_headers()
        else:
            super().do_GET()


class SandboxTests(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory()
        self.directory = Path(self.temporary.name)
        self.archive = self.directory / 'pause.oci.tar'
        self.digest = oci_archive(self.archive)
        self.config = {'image': IMAGE, 'architecture': 'arm64', 'archive_sha256': self.digest}
    def tearDown(self):
        self.temporary.cleanup()

    def test_archive_identity_platform_and_blob_integrity(self):
        sandbox.verify_archive(self.archive, IMAGE, 'arm64')
        for image, architecture in [(IMAGE + '-other', 'arm64'), (IMAGE, 'amd64')]:
            with self.assertRaises(sandbox.SandboxError):
                sandbox.verify_archive(self.archive, image, architecture)
        oci_archive(self.archive, corrupt=True)
        with self.assertRaisesRegex(sandbox.SandboxError, 'digest mismatch'):
            sandbox.verify_archive(self.archive, IMAGE, 'arm64')

    def test_archive_download_checksum_and_no_redirect(self):
        server = http.server.ThreadingHTTPServer(('127.0.0.1', 0), functools.partial(QuietHandler, directory=str(self.directory)))
        thread = threading.Thread(target=server.serve_forever, daemon=True)
        thread.start()
        try:
            c = dict(self.config, archive_url='http://127.0.0.1:' + str(server.server_port) + '/pause.oci.tar')
            destination = self.directory / 'downloaded'
            sandbox.download(c, destination)
            self.assertEqual(destination.read_bytes(), self.archive.read_bytes())
            destination.unlink()
            with self.assertRaisesRegex(sandbox.SandboxError, 'checksum'):
                sandbox.download(dict(c, archive_sha256='0'*64), destination)
            destination.unlink()
            with self.assertRaisesRegex(sandbox.SandboxError, 'redirect'):
                sandbox.download(dict(c, archive_url=c['archive_url'].replace('/pause.oci.tar', '/redirect')), destination)
        finally:
            server.shutdown()
            server.server_close()
            thread.join()

    def configuration(self, version=1):
        if version == 1:
            return 'version = 2\n[plugins."io.containerd.grpc.v1.cri"]\nsandbox_image = "registry.k8s.io/pause:3.10.2"\n[plugins."io.containerd.grpc.v1.cri".containerd]\nsnapshotter = "overlayfs"\n'
        return 'version = 3\n[plugins."io.containerd.cri.v1.images"]\nsnapshotter = "overlayfs"\n[plugins."io.containerd.cri.v1.images".pinned_images]\nsandbox = "registry.k8s.io/pause:3.10.2"\n'

    def test_preserves_unrelated_configuration_and_activates_after_import(self):
        for version in (1, 2):
            with self.subTest(version=version):
                config_path = self.directory / 'config.toml'
                config_path.write_text(self.configuration(version))
                calls = []
                def command(args):
                    calls.append(args)
                    if args[0] == 'containerd':
                        return Path(args[2]).read_bytes()
                    if args[0] == 'crictl':
                        self.assertTrue(any(c[0] == 'ctr' for c in calls))
                        return json.dumps({'status': {'repoTags': [IMAGE]}}).encode()
                    return b''
                with mock.patch.object(sandbox, 'CONFIG_PATH', config_path), mock.patch.object(sandbox, 'KUBELET_CONFIG', self.directory / 'absent'), mock.patch.object(sandbox, 'command', side_effect=command):
                    sandbox.configure_worker(self.config, self.archive)
                    first_config = config_path.read_bytes()
                    sandbox.configure_worker(self.config, self.archive)
                effective = tomllib.loads(first_config.decode())
                self.assertEqual(sandbox.get(effective, sandbox.sandbox_key(effective)), IMAGE)
                self.assertEqual(first_config, config_path.read_bytes())
                self.assertEqual(sum(c[:2] == ['systemctl', 'restart'] for c in calls), 1)

    def test_import_failure_and_joined_worker_do_not_change_configuration(self):
        path = self.directory / 'config.toml'
        original = self.configuration()
        path.write_text(original)
        def command(args):
            if args[0] == 'containerd':
                return path.read_bytes()
            raise sandbox.SandboxError('import failed')
        with mock.patch.object(sandbox, 'CONFIG_PATH', path), mock.patch.object(sandbox, 'KUBELET_CONFIG', self.directory / 'absent'), mock.patch.object(sandbox, 'command', side_effect=command):
            with self.assertRaisesRegex(sandbox.SandboxError, 'import failed'):
                sandbox.configure_worker(self.config, self.archive)
        self.assertEqual(path.read_text(), original)
        joined = self.directory / 'kubelet.conf'
        joined.touch()
        with mock.patch.object(sandbox, 'CONFIG_PATH', path), mock.patch.object(sandbox, 'KUBELET_CONFIG', joined), mock.patch.object(sandbox, 'command', side_effect=command):
            with self.assertRaisesRegex(sandbox.SandboxError, 'already joined'):
                sandbox.configure_worker(self.config, self.archive)
        self.assertEqual(path.read_text(), original)

    def test_failed_restart_rolls_back_and_never_continues_to_join(self):
        path = self.directory / 'config.toml'
        original = self.configuration()
        path.write_text(original)
        restarts = []
        def command(args):
            if args[0] == 'containerd': return Path(args[2]).read_bytes()
            if args[0] == 'crictl': return json.dumps({'status': {'repoTags': [IMAGE]}}).encode()
            if args[0] == 'systemctl':
                restarts.append(args)
                if len(restarts) == 1: raise sandbox.SandboxError('activation failed')
            return b''
        with mock.patch.object(sandbox, 'CONFIG_PATH', path), mock.patch.object(sandbox, 'KUBELET_CONFIG', self.directory / 'absent'), mock.patch.object(sandbox, 'command', side_effect=command):
            with self.assertRaisesRegex(sandbox.SandboxError, 'activation failed'):
                sandbox.configure_worker(self.config, self.archive)
        self.assertEqual(path.read_text(), original)
        self.assertEqual(len(restarts), 2)

    def test_symlink_config_is_rejected(self):
        target = self.directory / 'actual'
        target.write_text(self.configuration())
        link = self.directory / 'link'
        link.symlink_to(target)
        with mock.patch.object(sandbox, 'CONFIG_PATH', link), mock.patch.object(sandbox, 'command') as commands:
            with self.assertRaisesRegex(sandbox.SandboxError, 'regular file'):
                sandbox.configure_worker(self.config, self.archive)
            commands.assert_not_called()


if __name__ == '__main__':
    unittest.main()
