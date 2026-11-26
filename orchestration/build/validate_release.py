#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Require artifact-bound lifecycle and browser evidence before blueprint publication."""
import argparse
import json
from pathlib import Path
import re

from assemble import relative, sha256


def validate(stage, evidence_file):
    manifest = json.loads((stage / 'build-manifest.json').read_text())
    evidence = json.loads(evidence_file.read_text())
    if manifest['engine']['mode'] != 'checkout':
        raise ValueError('publication requires a build from the selected Git checkout')
    if manifest.get('source_dirty', True):
        raise ValueError('publication requires a clean, recorded source revision')
    tag = evidence.get('source_tag')
    if not isinstance(tag, str) or not tag or tag not in manifest.get('source_tags', []):
        raise ValueError('release evidence requires a Git tag recorded at the built commit')
    expected = {'source_tag': tag, 'source_revision': manifest['source_revision'],
                'engine_sha256': manifest['engine']['sha256'],
                'blueprint_sha256': manifest['blueprint_sha256']}
    for name, value in expected.items():
        if not value or evidence.get(name) != value:
            raise ValueError('release evidence does not match build input: ' + name)
    image = manifest.get('artifacts', {}).get('image', {}).get('digest', '')
    if not re.fullmatch(r'sha256:[a-f0-9]{64}', image) or evidence.get('image_digest') != image:
        raise ValueError('release evidence requires the exact built image digest')
    results = {}
    for check in ('deploy', 'validate', 'destroy', 'browser'):
        record = evidence.get('checks', {}).get(check, {})
        report = evidence_file.parent / relative(record.get('report', ''))
        if not report.resolve().is_relative_to(evidence_file.parent.resolve()):
            raise ValueError('release report escapes the evidence directory')
        if check != 'browser' and record.get('exec_mode') != 'standard':
            raise ValueError('dry-run or unspecified lifecycle mode cannot qualify a release')
        if report.is_symlink() or record.get('status') != 'passed' or sha256(report) != record.get('sha256'):
            raise ValueError('missing, failed or changed release report: ' + check)
        payload = json.loads(report.read_text())
        if check == 'browser':
            stats = payload.get('stats', {})
            if stats.get('unexpected', 1) != 0 or stats.get('expected', 0) < 1:
                raise ValueError('browser report has no passing tests or contains failures')
        elif payload.get('status') != 'completed' or not payload.get('task_completions') or any(result != 'success' for result in payload['task_completions']):
            raise ValueError('lifecycle report is not terminal successful: ' + check)
        results[check] = {'report': record['report'], 'sha256': record['sha256']}
    return {'schema_version': 1, 'status': 'PASS', **expected, 'image_digest': image,
            'checks': results, 'evidence_sha256': sha256(evidence_file)}


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--stage', type=Path, required=True)
    parser.add_argument('--evidence', type=Path, required=True)
    args = parser.parse_args()
    print(json.dumps(validate(args.stage.resolve(), args.evidence.resolve()), indent=2))
