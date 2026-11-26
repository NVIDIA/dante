#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Load and tag the exact selected OCI artifact for local development."""
import argparse
import json
from pathlib import Path
import re
import subprocess
from assemble import ROOT, relative, sha256
from container_build import oci_digest


def load(distribution, stage, tag):
    manifest = json.loads((stage / 'build-manifest.json').read_text())
    if manifest['blueprint'] != distribution:
        raise ValueError('artifact belongs to a different distribution')
    record = manifest['artifacts']['image']
    archive = stage / relative(record['path'])
    if archive.is_symlink() or not archive.resolve().is_relative_to(stage.resolve()):
        raise ValueError('image artifact escapes its staging directory')
    if sha256(archive) != record['sha256'] or oci_digest(archive) != record['digest']:
        raise ValueError('image artifact checksum mismatch')
    result = subprocess.check_output(['docker', 'image', 'load', '--input', str(archive)], text=True)
    identifiers = re.findall(r'^Loaded image ID: (sha256:[a-f0-9]{64})$', result, re.M)
    if len(identifiers) != 1:
        raise ValueError('Docker did not identify exactly one loaded image: ' + result)
    subprocess.run(['docker', 'image', 'tag', identifiers[0], tag], check=True)
    return {'tag': tag, 'image_id': identifiers[0], 'oci_digest': record['digest']}


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('distribution')
    parser.add_argument('--stage', type=Path)
    parser.add_argument('--tag')
    args = parser.parse_args()
    if not re.fullmatch('[a-z][a-z0-9-]*', args.distribution):
        parser.error('invalid distribution name')
    print(json.dumps(load(args.distribution, args.stage or ROOT / '.build' / args.distribution,
                          args.tag or 'dante-' + args.distribution + ':local'), indent=2))
