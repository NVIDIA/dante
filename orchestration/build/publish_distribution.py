#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Publish the exact qualified OCI artifact without rebuilding source."""
import argparse
import hashlib
import json
from pathlib import Path
import subprocess

from assemble import relative, sha256
from container_build import oci_digest
from validate_release import validate


def qualified_artifact(stage, evidence):
    receipt = validate(stage, evidence)
    record = json.loads((stage / 'build-manifest.json').read_text())['artifacts']['image']
    archive = stage / relative(record['path'])
    if not archive.resolve().is_relative_to(stage.resolve()) or archive.is_symlink():
        raise ValueError('image artifact escapes the selected staging directory')
    if sha256(archive) != record['sha256'] or oci_digest(archive) != receipt['image_digest']:
        raise ValueError('qualified image artifact has changed')
    return archive, receipt


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--stage', required=True, type=Path)
    parser.add_argument('--evidence', required=True, type=Path)
    parser.add_argument('--destination', required=True, help='Registry repository:tag; credentials use the normal skopeo auth store')
    args = parser.parse_args()
    if '://' in args.destination or args.destination.startswith('-'):
        parser.error('destination must be a registry repository:tag')
    artifact, receipt = qualified_artifact(args.stage.resolve(), args.evidence.resolve())
    destination = 'docker://' + args.destination
    subprocess.run(['skopeo', 'copy', '--all', '--preserve-digests', 'oci-archive:' + str(artifact), destination], check=True)
    remote = subprocess.check_output(['skopeo', 'inspect', '--raw', destination])
    if 'sha256:' + hashlib.sha256(remote).hexdigest() != receipt['image_digest']:
        raise ValueError('published image digest does not match the qualified artifact')
    print(json.dumps({**receipt, 'destination': args.destination}, indent=2))
