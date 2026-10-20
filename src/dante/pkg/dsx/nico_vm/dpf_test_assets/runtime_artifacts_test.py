# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
import importlib.util
import json
from pathlib import Path
import sys
import tempfile
import unittest

sys.dont_write_bytecode = True
root = Path(sys.argv.pop(1))
def load(name):
    spec = importlib.util.spec_from_file_location(name, root / (name + '.py'))
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module
artifacts = load('runtime_artifacts')
binding = load('bind_deployment')
sys.modules['runtime_artifacts'] = artifacts
rearming = load('rearm-runtime')

class RuntimeArtifactsTest(unittest.TestCase):
    def test_missing_and_modified_artifacts_are_rejected(self):
        with tempfile.TemporaryDirectory() as temporary:
            runtime = Path(temporary)
            with self.assertRaises(ValueError):
                artifacts.main('record', runtime)
            for name in artifacts.REQUIRED:
                path = runtime / name
                path.parent.mkdir(parents=True, exist_ok=True)
                path.write_text('prepared\n')
            artifacts.main('record', runtime)
            artifacts.main('check', runtime)
            (runtime / 'bin/bmc-proxy').write_text('changed')
            with self.assertRaises(ValueError):
                artifacts.main('check', runtime)

    def test_receipt_covers_cni_archive_and_additional_boot_media(self):
        for changed in ('cni/cni-image.tar.gz', 'boot-artifacts/aarch64/additional.efi'):
            with self.subTest(changed=changed), tempfile.TemporaryDirectory() as temporary:
                runtime = Path(temporary)
                for name in (*artifacts.REQUIRED, 'boot-artifacts/aarch64/additional.efi'):
                    path = runtime / name
                    path.parent.mkdir(parents=True, exist_ok=True)
                    path.write_bytes(b'complete built artifact')
                artifacts.main('record', runtime)
                receipt = json.loads((runtime / 'runtime-artifacts.json').read_text())
                self.assertIn(changed, receipt['sha256'])
                artifacts.main('check', runtime)
                (runtime / changed).write_bytes(b'truncated')
                with self.assertRaises(ValueError):
                    artifacts.main('check', runtime)

    def test_rearm_preserves_artifacts_and_rejects_unsafe_state(self):
        with tempfile.TemporaryDirectory() as temporary:
            runtime = Path(temporary)
            for name in artifacts.REQUIRED:
                path = runtime / name
                path.parent.mkdir(parents=True, exist_ok=True)
                path.write_text('prepared\n')
            artifacts.main('record', runtime)
            (runtime / '.dante-owned').write_text(str(runtime))
            (runtime / 'activated').touch()
            rearming.rearm(runtime)
            self.assertTrue((runtime / 'activated').exists())
            (runtime / 'destroyed').touch()
            (runtime / 'certificate-lock-owned').touch()
            with self.assertRaises(ValueError):
                rearming.rearm(runtime)
            (runtime / 'certificate-lock-owned').unlink()
            (runtime / 'backups').symlink_to(runtime / 'bin')
            with self.assertRaises(ValueError):
                rearming.rearm(runtime)
            self.assertTrue((runtime / 'activated').exists())
            (runtime / 'backups').unlink()
            (runtime / 'bin/bmc-proxy').write_text('changed')
            with self.assertRaises(ValueError):
                rearming.rearm(runtime)
            self.assertTrue((runtime / 'destroyed').exists())
            (runtime / 'bin/bmc-proxy').write_text('prepared\n')
            rearming.rearm(runtime)
            artifacts.main('check', runtime)
            self.assertFalse((runtime / 'destroyed').exists())
            self.assertFalse((runtime / 'activated').exists())
            self.assertEqual(list((runtime / 'backups').iterdir()), [])
            rearming.rearm(runtime)

    def test_binding_preserves_artifact_identity_and_rejects_mismatch(self):
        with tempfile.TemporaryDirectory() as temporary:
            runtime = Path(temporary)
            config = {key: key for key in ('working_directory', 'source_path', 'registry', 'image_tag',
                      'chart_version', 'scout_binary_path', 'pxe_artifact_base_image', 'pod_cidr')}
            (runtime / 'config.json').write_text(json.dumps(config))
            (runtime / 'environment').write_text('export ORIGINAL=value\n')
            requested = dict(config, kubeconfig_path='/cluster/config', kubectl_path='/bin/kubectl')
            binding.bind(runtime, requested)
            first = (runtime / 'environment').read_text()
            binding.bind(runtime, requested)
            self.assertEqual((runtime / 'environment').read_text(), first)
            self.assertEqual(json.loads((runtime / 'config.json').read_text()), config)
            requested['image_tag'] = 'different'
            with self.assertRaises(ValueError):
                binding.bind(runtime, requested)
            self.assertEqual((runtime / 'environment').read_text(), first)

    def test_runtime_builder_never_calls_disk_build_or_kubernetes(self):
        script = (root / 'build-runtime.sh').read_text()
        for forbidden in ('image build', 'stack build', 'stack up', 'kubectl', 'microk8s'):
            self.assertNotIn(forbidden, script)

if __name__ == '__main__':
    unittest.main()
