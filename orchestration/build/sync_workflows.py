#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Maintain GitHub-required workflow entrypoints from blueprint-owned sources."""
import argparse
from assemble import ROOT, REPOSITORY_ROOT

if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--write', action='store_true', help='Explicitly refresh root entrypoints')
    args = parser.parse_args()
    for source in sorted((ROOT / 'blueprints').glob('*/assets/ci/workflows/*.yml')):
        target = REPOSITORY_ROOT / '.github/workflows' / source.name
        if args.write:
            target.write_bytes(source.read_bytes())
        elif not target.is_file() or target.read_bytes() != source.read_bytes():
            raise SystemExit('stale GitHub entrypoint; run build/sync_workflows.py --write: ' + source.name)
