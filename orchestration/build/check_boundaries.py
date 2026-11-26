#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Audit canonical engine imports and declared blueprint ownership boundaries."""
import argparse
import json
from pathlib import Path
import re

from assemble import ROOT, CONTRACT, read_blueprint

PREFIX = 'github.com/nvidia/dante/src/dante/'


def audit(root=ROOT):
    engine = root / 'engine/src/dante'
    findings = []
    edges = []
    for source in sorted(engine.rglob('*.go')):
        for package in re.findall(r'"(' + re.escape(PREFIX) + r'[^"\n]+)"', source.read_text()):
            target = engine / package.removeprefix(PREFIX)
            edges.append({'source': source.relative_to(root).as_posix(), 'target': package})
            if not target.is_dir():
                findings.append({'source': source.relative_to(root).as_posix(), 'target': package,
                                 'reason': 'engine imports a package outside its source boundary'})
    blueprints = []
    for directory in sorted((root / 'blueprints').iterdir()):
        if not (directory / 'blueprint.yaml').is_file():
            continue
        read_blueprint(root, directory.name)
        blueprints.append({'name': directory.name, 'contract': list(CONTRACT)})
    return {'schema_version': 1, 'status': 'PASS' if not findings else 'FAIL',
            'engine_imports': edges, 'blueprints': blueprints, 'findings': findings}


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--output', type=Path)
    args = parser.parse_args()
    result = audit()
    text = json.dumps(result, indent=2) + '\n'
    if args.output:
        args.output.write_text(text)
    else:
        print(text)
    raise SystemExit(0 if result['status'] == 'PASS' else 1)
