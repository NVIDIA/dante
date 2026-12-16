# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Restore manifest-listed source files only into the temporary assembly tree."""
from fnmatch import fnmatchcase
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
import tarfile
import tempfile


def cached_archive(repository, revision, digest):
    if not (re.fullmatch(r'[A-Za-z0-9_-]+/[A-Za-z0-9_-]+', repository)
            and re.fullmatch('[0-9a-f]{40}', revision) and re.fullmatch('[0-9a-f]{64}', digest)):
        raise ValueError('invalid source archive pin')
    cache = Path(os.environ.get('XDG_CACHE_HOME') or Path.home() / '.cache') / 'dante/sources'
    cache.mkdir(parents=True, exist_ok=True)
    target = cache / (digest + '.tar.gz')
    if target.is_file() and hashlib.sha256(target.read_bytes()).hexdigest() == digest:
        return target
    url = f'https://codeload.github.com/{repository}/tar.gz/{revision}'
    with tempfile.TemporaryDirectory(dir=cache) as temporary:
        download = Path(temporary) / 'archive'
        subprocess.run(['curl', '-fsSL', '--retry', '3', '--max-time', '120',
                        '--output', str(download), url], check=True)
        if hashlib.sha256(download.read_bytes()).hexdigest() != digest:
            raise ValueError('source archive checksum mismatch for ' + repository)
        download.replace(target)
    return target


def restore_sources(stage, spec):
    """Compose local recipes and pinned dependencies, in decreasing precedence."""
    from assemble import relative

    root = stage / relative(spec['root'])
    profile = stage / relative(spec['profile'])
    prefix = relative(spec['profile_path'])
    if not root.is_dir() or not profile.is_dir():
        raise ValueError('missing source or profile directory')
    for pin in spec['archives']:
        if pin['repository'] not in ('dsx-ai-factory/vmctl', 'dsx-ai-factory/vmctl-library'):
            raise ValueError('unsupported VM dependency')
        archive = cached_archive(pin['repository'], pin['revision'], pin['sha256'])
        missing = set(pin['include'])
        with tarfile.open(archive, 'r:gz') as bundle:
            for member in bundle:
                name = member.name.partition('/')[2]
                if not name or not member.isfile():
                    continue
                path = relative(name)
                if path.parts[0] in ('examples', 'stock') or name.endswith(('_test.go', '.md')):
                    continue
                if set(path.parts) & {'tests', 'testdata'}:
                    continue
                matches = {pattern for pattern in pin['include'] if fnmatchcase(name, pattern)}
                if not matches or any(fnmatchcase(name, p) for p in pin.get('exclude', [])):
                    continue
                missing -= matches
                if path.name in ('go.mod', 'go.sum') or path.suffix == '.go':
                    path = Path(name + '.txt')
                target = root / path
                if not target.exists():
                    target.parent.mkdir(parents=True, exist_ok=True)
                    target.write_bytes(bundle.extractfile(member).read())
        if missing:
            raise ValueError('unmatched dependency patterns: ' + ', '.join(sorted(missing)))

    # The runtime and publication tools consume the same generated inventory.
    entries = {}
    for directory in (root, profile):
        for file in sorted(directory.rglob('*')):
            if not file.is_file():
                continue
            local = file.relative_to(directory)
            if directory == profile:
                name, storage = (prefix / local).as_posix(), '_dpf/' + local.as_posix()
            else:
                name = storage = local.as_posix()
                if name.endswith(('.go.txt', 'go.mod.txt', 'go.sum.txt')):
                    name = name[:-4]
            if name in entries or name == 'manifest.json':
                raise ValueError('duplicate source input: ' + name)
            entries[name] = dict(path=name, storage=storage, sha256=hashlib.sha256(file.read_bytes()).hexdigest())
    files = [entries[key] for key in sorted(entries)]
    identity = hashlib.sha256(json.dumps(files, sort_keys=True).encode()).hexdigest()
    manifest = dict(source='DANTE NICo', snapshot_sha256=identity, files=files)
    (root / 'manifest.json').write_text(json.dumps(manifest, indent=2) + '\n')
