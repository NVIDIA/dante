#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Select CI distributions and their checkout dependency consumers."""
import argparse
import json
import subprocess
from assemble import ROOT


def affected(paths):
    names = sorted(p.name for p in (ROOT / 'blueprints').iterdir() if (p / 'blueprint.yaml').is_file())
    dependencies = {name: {item['name'] for item in json.loads((ROOT / 'blueprints' / name / 'blueprint.yaml').read_text()).get('blueprint_dependencies', [])} for name in names}
    result = set()
    for path in paths:
        path = path.removeprefix('orchestration/')
        if path.startswith(('build/', '.github/', 'docs/')) or path in ('Justfile', 'AGENTS.md', '.gitattributes', '.gitignore'):
            result.update(['engine', *names])
        elif path.startswith('engine/'):
            result.update(['engine', *names])
        elif path.startswith('blueprints/'):
            name = path.split('/')[1]
            if name in names:
                result.add(name)
    while True:
        consumers = {name for name, inputs in dependencies.items() if inputs & result}
        if consumers <= result:
            return sorted(result)
        result.update(consumers)


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--base')
    args = parser.parse_args()
    paths = subprocess.check_output(['git', 'diff', '--name-only', args.base, 'HEAD'], cwd=ROOT, text=True).splitlines() if args.base else ['build/']
    print(json.dumps(affected(paths)))
