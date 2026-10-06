# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
import importlib.util
import json
from pathlib import Path
import tempfile
import unittest

spec = importlib.util.spec_from_file_location('dpf_runtime_image', Path(__file__).with_name('dpf-runtime-image.py'))
recipe = importlib.util.module_from_spec(spec)
spec.loader.exec_module(recipe)


class DPFImageRecipeTest(unittest.TestCase):
    def config(self):
        return {'architecture': 'arm64', 'images': {
            recipe.ALPINE: 'nvcr.io/example/mirror-alpine:approved',
            recipe.BUSYBOX: 'nvcr.io/example/mirror-busybox:approved',
            **{'registry.k8s.io/' + c + ':v1.34.0': 'nvcr.io/example/' + c + ':v1.34.0' for c in recipe.COMPONENTS}}}

    def record(self, config=None, base=None, code=b'recipe'):
        return recipe.inputs(config or self.config(), base or ('nvcr.io/nvidia/doca/dpf-system@sha256:' + 'a'*64), 'arm64', code)

    def test_key_covers_recipe_architecture_base_and_selected_inputs(self):
        original = self.record()
        config = self.config()
        config['images']['unrelated.example/image:v1'] = 'nvcr.io/example/unrelated:v1'
        self.assertEqual(original['key'], self.record(config)['key'])
        config['images'][recipe.BUSYBOX] = 'nvcr.io/example/busybox:v2'
        self.assertNotEqual(original['key'], self.record(config)['key'])
        self.assertNotEqual(original['key'], self.record(code=b'changed-recipe')['key'])
        self.assertNotEqual(original['key'], self.record(base='nvcr.io/nvidia/doca/dpf-system@sha256:' + 'b'*64)['key'])
        config['architecture'] = 'amd64'
        with self.assertRaises(ValueError):
            self.record(config)

    def test_control_plane_ref_changes_fail_instead_of_silently_changing_versions(self):
        for replacement in ('nvcr.io/other/kube-scheduler:v1.34.0', 'nvcr.io/example/kube-scheduler:v1.35.0', 'nvcr.io/example/kube-scheduler@sha256:' + 'a'*64):
            config = self.config()
            config['images']['registry.k8s.io/kube-scheduler:v1.34.0'] = replacement
            with self.assertRaises(ValueError):
                self.record(config)

    def test_output_uses_controller_owned_repository_and_service_account(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            files = {
                'internal/clustermanager/kamaji/manifests/keepalived.yaml': 'image: '+recipe.ALPINE.removeprefix('docker.io/library/'),
                'internal/operator/inventory/dpu_provisioning_controller_manifests.go': 'Image: "busybox:1.36",',
                'internal/clustermanager/kamaji/handler.go': 'Deployment: kamajiv1.DeploymentSpec{\nReplicas: three,\n}',
            }
            for name, value in files.items():
                path = root / name
                path.parent.mkdir(parents=True, exist_ok=True)
                path.write_text(value)
            recipe.patch_source(root, self.record())
            self.assertIn('nvcr.io/example/mirror-alpine:approved', (root / next(iter(files))).read_text())
            generated = (root / 'internal/clustermanager/kamaji/handler.go').read_text()
            self.assertIn('Registry: "nvcr.io/example"', generated)
            self.assertIn('ServiceAccountName: "dante-dpf-control-plane"', generated)
            self.assertIn('Replicas: three', generated)
            with self.assertRaises(ValueError):
                recipe.patch_source(root, self.record())

    def test_missing_mapping_or_unpinned_base_is_rejected(self):
        config = self.config()
        del config['images'][recipe.ALPINE]
        with self.assertRaises(ValueError):
            self.record(config)
        with self.assertRaises(ValueError):
            self.record(base='nvcr.io/nvidia/doca/dpf-system:v26.4.0')


if __name__ == '__main__':
    unittest.main()
