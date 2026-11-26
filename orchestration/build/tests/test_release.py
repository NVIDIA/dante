# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Git release identities must bind actual reports and built input bytes."""
import json
from pathlib import Path
import sys
import tempfile
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
from assemble import sha256
from validate_release import validate


class PublicationEvidenceTests(unittest.TestCase):
    def setUp(self):
        self.directory = tempfile.TemporaryDirectory()
        self.addCleanup(self.directory.cleanup)
        self.root = Path(self.directory.name)
        self.stage = self.root / 'stage'
        self.stage.mkdir()
        self.manifest = {'engine': {'mode': 'checkout', 'sha256': 'a' * 64},
                         'blueprint_sha256': 'b' * 64, 'source_revision': 'c' * 40,
                         'source_dirty': False, 'source_tags': ['v1.0.0'], 'artifacts': {'image': {'digest': 'sha256:' + 'd' * 64}}}
        self.evidence = {'source_tag': 'v1.0.0', 'engine_sha256': 'a' * 64, 'blueprint_sha256': 'b' * 64,
                         'source_revision': 'c' * 40, 'image_digest': 'sha256:' + 'd' * 64, 'checks': {}}
        for name in ('deploy', 'validate', 'destroy', 'browser'):
            report = self.root / (name + '.json')
            payload = {'stats': {'expected': 2, 'unexpected': 0}} if name == 'browser' else {'status': 'completed', 'task_completions': ['success']}
            report.write_text(json.dumps(payload))
            self.evidence['checks'][name] = {'status': 'passed', 'exec_mode': 'standard',
                                            'report': report.name, 'sha256': sha256(report)}
        self.evidence_path = self.root / 'evidence.json'
        self.save()

    def save(self):
        (self.stage / 'build-manifest.json').write_text(json.dumps(self.manifest))
        self.evidence_path.write_text(json.dumps(self.evidence))

    def test_matching_git_tag_and_terminal_reports_qualify(self):
        self.assertEqual(validate(self.stage, self.evidence_path)['status'], 'PASS')

    def test_new_engine_blueprint_or_image_invalidates_old_evidence(self):
        for name in ('source_tag', 'engine_sha256', 'blueprint_sha256', 'source_revision', 'image_digest'):
            original = self.evidence[name]
            self.evidence[name] = 'different'
            self.save()
            with self.assertRaises(ValueError):
                validate(self.stage, self.evidence_path)
            self.evidence[name] = original

    def test_dirty_or_untagged_source_cannot_be_published(self):
        for dirty, tags in [(True, ['v1.0.0']), (False, [])]:
            self.manifest['source_dirty'] = dirty
            self.manifest['source_tags'] = tags
            self.save()
            with self.assertRaises(ValueError):
                validate(self.stage, self.evidence_path)

    def test_missing_or_different_release_tag_is_rejected(self):
        for tag in [None, '', 'v0.9.0']:
            self.evidence['source_tag'] = tag
            self.save()
            with self.assertRaisesRegex(ValueError, 'Git tag'):
                validate(self.stage, self.evidence_path)

    def test_dry_run_is_not_live_qualification(self):
        self.evidence['checks']['deploy']['exec_mode'] = 'dry-run'
        self.save()
        with self.assertRaisesRegex(ValueError, 'mode'):
            validate(self.stage, self.evidence_path)

    def test_changed_or_failed_report_invalidates_qualification(self):
        report = self.root / 'destroy.json'
        report.write_text(json.dumps({'status': 'running', 'task_completions': ['success']}))
        with self.assertRaises(ValueError):
            validate(self.stage, self.evidence_path)
        self.evidence['checks']['destroy']['sha256'] = sha256(report)
        self.save()
        with self.assertRaisesRegex(ValueError, 'terminal'):
            validate(self.stage, self.evidence_path)

    def test_empty_browser_run_does_not_qualify(self):
        report = self.root / 'browser.json'
        report.write_text(json.dumps({'stats': {'expected': 0, 'unexpected': 0}}))
        self.evidence['checks']['browser']['sha256'] = sha256(report)
        self.save()
        with self.assertRaisesRegex(ValueError, 'browser'):
            validate(self.stage, self.evidence_path)


if __name__ == '__main__':
    unittest.main()
