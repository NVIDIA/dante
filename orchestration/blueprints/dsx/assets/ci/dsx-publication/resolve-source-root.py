#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Select the assembled DSX tree or a historical publisher checkout."""
import argparse
from pathlib import Path
import subprocess
import sys


def resolve(source):
    source = Path(source).resolve(strict=True)
    if (source / 'orchestration/blueprints/dsx/blueprint.yaml').is_file():
        source = source / 'orchestration'
    if (source / 'blueprints/dsx/blueprint.yaml').is_file():
        assembler = source / 'build/assemble.py'
        if not assembler.is_file():
            raise ValueError('DSX blueprint source is missing its assembler')
        subprocess.run([sys.executable, str(assembler), 'dsx'], cwd=source, check=True, stdout=sys.stderr)
        selected = source / '.build/dsx'
    else:
        selected = source
    if not (selected / 'src/dante/go.mod').is_file():
        raise ValueError('publisher source has no DANTE Go module')
    return selected


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('source', type=Path)
    parser.add_argument('--github-env', type=Path)
    args = parser.parse_args()
    selected = str(resolve(args.source))
    if any(character in selected for character in '\r\n'):
        raise ValueError('publisher path must fit on one environment line')
    if args.github_env:
        with args.github_env.open('a') as output:
            output.write('PUBLISHER_ROOT=' + selected + '\n')
    print(selected)


if __name__ == '__main__':
    main()
