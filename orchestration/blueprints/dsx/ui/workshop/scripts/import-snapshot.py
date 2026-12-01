# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Extract the explicitly pinned upstream files into a NEW review directory.

Never overwrites the integrated DANTE tree. Review upstream changes and reapply
DANTE adaptations before updating the pin, file hashes and browser allowlist.
"""
import argparse
import hashlib
import json
from pathlib import Path
import subprocess


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('--source', type=Path, required=True)
    p.add_argument('--output', type=Path, required=True)
    args = p.parse_args()
    manifest = json.loads((Path(__file__).resolve().parents[1] / 'import-manifest.json').read_text())
    if args.output.exists():
        p.error('output must be a new directory')
    files = []
    for item in manifest['files']:
        name = item['path']
        if Path(name).is_absolute() or '..' in Path(name).parts:
            p.error('unsafe manifest path')
        data = subprocess.check_output(['git', '-C', str(args.source), 'show', manifest['commit'] + ':' + name])
        if hashlib.sha256(data).hexdigest() != item['sha256']:
            p.error('source hash mismatch: ' + name)
        files.append((name, data))
    args.output.mkdir(parents=True)
    for name, data in files:
        target = args.output / name
        target.parent.mkdir(parents=True, exist_ok=True)
        target.write_bytes(data)
    print(f'Extracted {len(files)} verified source files at {manifest["commit"]}')


if __name__ == '__main__':
    main()
