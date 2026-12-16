# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Observable checkout isolation, source provenance and conflict checks for assembly."""
import json
from pathlib import Path
import sys
import tempfile
import unittest
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
from assemble import CONTRACT, assemble, sha256, tree_manifest, combined_registration, fingerprint


class AssemblyTests(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory()
        self.addCleanup(self.temporary.cleanup)
        self.root = Path(self.temporary.name)
        self.engine = self.root / 'engine'
        self.engine.mkdir()
        (self.engine / 'engine.txt').write_text('local engine')
        self.blueprint = self.root / 'blueprints/example'
        for role in CONTRACT:
            (self.blueprint / role).mkdir(parents=True)
        (self.blueprint / 'lib/client.go').write_text('package client\n')
        self.manifest = {'schema_version': 1, 'name': 'example',
                         'mounts': [{'source': 'lib/client.go', 'destination': 'src/dante/pkg/example/client.go'}]}
        self.save()

    def save(self):
        (self.blueprint / 'blueprint.yaml').write_text(json.dumps(self.manifest))

    def assemble(self, **kwargs):
        return assemble('example', root=self.root, **kwargs)

    def test_only_selected_blueprint_and_declared_destinations_are_assembled(self):
        sibling = self.root / 'blueprints/unselected'
        sibling.mkdir()
        (sibling / 'private-component.txt').write_text('unrelated')
        before = tree_manifest(self.blueprint)
        stage = self.assemble()
        self.assertEqual((stage / 'engine.txt').read_text(), 'local engine')
        self.assertTrue((stage / 'src/dante/pkg/example/client.go').is_file())
        self.assertFalse(any(p.name == 'private-component.txt' for p in stage.rglob('*')))
        self.assertEqual(tree_manifest(self.blueprint), before)
        record = json.loads((stage / 'build-manifest.json').read_text())
        self.assertEqual(record['engine']['sha256'], fingerprint(tree_manifest(self.engine)))
        self.assertFalse(record['publication_ready'])

    def test_normal_build_uses_engine_from_selected_checkout(self):
        self.assemble()
        (self.engine / 'engine.txt').write_text('updated engine')
        stage = self.assemble()
        self.assertEqual((stage / 'engine.txt').read_text(), 'updated engine')
        record = json.loads((stage / 'build-manifest.json').read_text())
        self.assertEqual(record['engine']['mode'], 'checkout')
        self.assertEqual(record['engine']['sha256'], fingerprint(tree_manifest(self.engine)))

    def test_nested_orchestration_assembles_repository_legal_inputs(self):
        repository = self.root / 'repository'
        source = repository / 'orchestration'
        source.mkdir(parents=True)
        self.engine.rename(source / 'engine')
        (self.root / 'blueprints').rename(source / 'blueprints')
        (repository / 'LICENSE').write_text('test license fixture')
        (source / 'docs/licenses').mkdir(parents=True)
        (source / 'docs/licenses/inventory.json').write_text('{}')
        stage = assemble('example', root=source)
        self.assertEqual(stage, (source / '.build/example').resolve())
        self.assertEqual((stage / 'LICENSE').read_text(), 'test license fixture')
        self.assertEqual((stage / 'docs/licenses/inventory.json').read_text(), '{}')
        self.assertFalse((source / 'LICENSE').exists())

    def test_legacy_local_engine_alias_selects_same_source(self):
        normal = json.loads((self.assemble() / 'build-manifest.json').read_text())
        alias = json.loads((self.assemble(local_engine=True) / 'build-manifest.json').read_text())
        self.assertEqual(normal, alias)

    def test_failure_preserves_previous_staging(self):
        stage = self.assemble()
        before = tree_manifest(stage)
        self.manifest['mounts'][0]['source'] = 'lib/missing.go'
        self.save()
        with self.assertRaisesRegex(ValueError, 'missing assembly input'):
            self.assemble()
        self.assertEqual(tree_manifest(stage), before)

    def test_engine_changes_during_generation_cannot_be_mislabelled(self):
        with patch('assemble.generate', side_effect=lambda *args: (self.engine / 'engine.txt').write_text('changed')):
            with self.assertRaisesRegex(ValueError, 'engine source changed'):
                self.assemble()

    def test_records_tag_and_commit_and_rejects_identity_change(self):
        with patch('assemble.git_revision', return_value='a' * 40), patch('assemble.git_tags', return_value=['v1.0.0']):
            record = json.loads((self.assemble() / 'build-manifest.json').read_text())
            self.assertEqual(record['source_revision'], 'a' * 40)
            self.assertEqual(record['source_tags'], ['v1.0.0'])
        with patch('assemble.git_tags', side_effect=[['v1.0.0'], ['v2.0.0']]):
            with self.assertRaisesRegex(ValueError, 'Git release identity changed'):
                self.assemble()

    def test_removed_archive_pins_fail_instead_of_being_silently_ignored(self):
        self.manifest['engine'] = {'archive': 'obsolete.tar.gz', 'sha256': 'a' * 64}
        self.save()
        with self.assertRaisesRegex(ValueError, 'unknown blueprint manifest fields'):
            self.assemble()

    def test_engine_and_blueprint_destination_collision_is_rejected(self):
        self.manifest['mounts'][0]['destination'] = 'engine.txt'
        self.save()
        with self.assertRaisesRegex(ValueError, 'destination conflict'):
            self.assemble()

    def test_sibling_mounts_cannot_overwrite_each_other(self):
        self.manifest['mounts'].append(dict(self.manifest['mounts'][0]))
        self.save()
        with self.assertRaisesRegex(ValueError, 'destination conflict'):
            self.assemble()

    def test_file_list_mount_copies_only_declared_assets(self):
        listing = self.blueprint / 'ui/bundle.json'
        listing.write_text(json.dumps(['assets/app.js']))
        (self.blueprint / 'ui/assets').mkdir()
        (self.blueprint / 'ui/assets/app.js').write_text('application')
        (self.blueprint / 'ui/preview.png').write_bytes(b'preview')
        self.manifest['mounts'].append({'source': 'ui', 'file_list': 'bundle.json', 'destination': 'dist'})
        self.save()
        stage = self.assemble()
        self.assertEqual(tree_manifest(stage / 'dist'), {'assets/app.js': sha256(self.blueprint / 'ui/assets/app.js')})
        for entry, error in [('absent.js', 'missing mount file'), ('../lib/client.go', 'unsafe assembly path')]:
            with self.subTest(entry=entry):
                listing.write_text(json.dumps([entry]))
                with self.assertRaisesRegex(ValueError, error):
                    self.assemble()

    def test_unsafe_paths_are_rejected(self):
        for path in ('../escape', '/absolute', '.git/config'):
            with self.subTest(path=path):
                self.manifest['mounts'][0]['destination'] = path
                self.save()
                with self.assertRaisesRegex(ValueError, 'unsafe'):
                    self.assemble()

    def test_missing_contract_directory_is_rejected(self):
        (self.blueprint / 'workflows').rmdir()
        with self.assertRaisesRegex(ValueError, 'contract directory'):
            self.assemble()

    def test_source_symlink_is_rejected(self):
        source = self.blueprint / 'lib/client.go'
        source.unlink()
        source.symlink_to(self.engine / 'engine.txt')
        with self.assertRaisesRegex(ValueError, 'symlink'):
            self.assemble()

    def test_unowned_output_is_preserved(self):
        output = self.root / '.build/example'
        output.mkdir(parents=True)
        (output / 'operator-work').write_text('keep')
        with self.assertRaisesRegex(ValueError, 'unowned'):
            self.assemble()
        self.assertEqual((output / 'operator-work').read_text(), 'keep')

    def test_canonical_output_is_rejected(self):
        with self.assertRaisesRegex(ValueError, 'output'):
            self.assemble(output=self.blueprint)

    def test_artifact_dependencies_are_verified_and_recorded(self):
        artifact = self.blueprint / 'assets/input.bin'
        artifact.write_bytes(b'immutable input')
        self.manifest['dependencies'] = [{'name': 'fixture', 'source': 'assets/input.bin',
                                         'destination': 'assets/input.bin', 'sha256': sha256(artifact)}]
        self.save()
        stage = self.assemble()
        self.assertEqual((stage / 'assets/input.bin').read_bytes(), artifact.read_bytes())
        artifact.write_bytes(b'changed')
        with self.assertRaisesRegex(ValueError, 'dependency checksum'):
            self.assemble()

    def add_library(self):
        dependency = self.root / 'blueprints/library'
        for role in CONTRACT:
            (dependency / role).mkdir(parents=True)
        (dependency / 'lib/helper.go').write_text('checkout library')
        declared = {'schema_version': 1, 'name': 'library',
                    'mounts': [{'source': 'lib/helper.go', 'destination': 'src/dante/pkg/library/helper.go'}]}
        (dependency / 'blueprint.yaml').write_text(json.dumps(declared))
        self.manifest['blueprint_dependencies'] = [{'name': 'library'}]
        self.save()
        return dependency

    def test_dependency_uses_same_checkout_and_records_source_hash(self):
        dependency = self.add_library()
        self.assemble()
        (dependency / 'lib/helper.go').write_text('updated library')
        stage = self.assemble()
        self.assertEqual((stage / 'src/dante/pkg/library/helper.go').read_text(), 'updated library')
        record = json.loads((stage / 'build-manifest.json').read_text())
        self.assertEqual(record['blueprint_dependencies'], [{'name': 'library', 'source_sha256': fingerprint(tree_manifest(dependency))}])

    def test_missing_checkout_dependency_is_not_downloaded(self):
        self.add_library()
        (self.root / 'blueprints/library/blueprint.yaml').unlink()
        with self.assertRaises(FileNotFoundError):
            self.assemble()

    def test_dependency_cycles_are_rejected(self):
        dependency = self.add_library()
        path = dependency / 'blueprint.yaml'
        manifest = json.loads(path.read_text())
        manifest['blueprint_dependencies'] = [{'name': 'example'}]
        path.write_text(json.dumps(manifest))
        with self.assertRaisesRegex(ValueError, 'dependency cycle'):
            self.assemble()

    def test_dependency_changes_during_generation_are_rejected(self):
        dependency = self.add_library()
        with patch('assemble.generate', side_effect=lambda *args: (dependency / 'lib/helper.go').write_text('changed')):
            with self.assertRaisesRegex(ValueError, 'dependency source changed'):
                self.assemble()

    def test_conflicting_dependency_versions_fail_before_registration(self):
        selected = [(None, {'name': 'one', 'go_require': {'module': 'v1.0.0'}}),
                    (None, {'name': 'two', 'go_require': {'module': 'v2.0.0'}})]
        with self.assertRaisesRegex(ValueError, 'conflicting Go'):
            combined_registration(selected)


if __name__ == '__main__':
    unittest.main()
