#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Build the multi-role Mirage image with recorded, pinned inputs."""
import argparse
import json
import platform
from assemble import ROOT, assemble, read_blueprint
from container_build import build_container

if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--platform', choices=('native', 'linux/arm64', 'linux/amd64'), default='native')
    args = parser.parse_args()
    target = args.platform
    if target == 'native':
        target = 'linux/arm64' if platform.machine().lower() in ('arm64', 'aarch64') else 'linux/amd64'
    stage = assemble('dsx', output=ROOT / '.build/mirage')
    record = json.loads((stage / 'build-manifest.json').read_text())
    record['component'] = 'mirage'
    (stage / 'build-manifest.json').write_text(json.dumps(record, indent=2, sort_keys=True) + '\n')
    images = read_blueprint(ROOT, 'dsx')[1]['container']['images']
    print(build_container(stage, {'file': 'container/Dockerfile.dsx', 'target': 'mirage', 'images': {'BUILDER_IMAGE': images['BUILDER_IMAGE']}}, target))
