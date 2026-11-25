#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Build, test and document a selected DANTE distribution from disposable staging."""
import argparse
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile

from assemble import ROOT, assemble, fingerprint, read_blueprint, relative, sha256, tree_manifest, go_environment


def run(command, cwd):
    environment = go_environment(cwd)
    subprocess.run(command, cwd=cwd, env=environment, check=True)


def frontend(stage, manifest):
    module = stage / 'src/dante'
    def code_inputs():
        return {path.relative_to(module).as_posix(): sha256(path) for path in module.rglob('*')
                if path.is_file() and (path.suffix == '.go' or path.name in ('go.mod', 'go.sum'))}
    original_code = code_inputs()
    ui = stage / 'src/report-visualizer'
    if not ui.is_dir():
        return
    identity = fingerprint(tree_manifest(ui))
    cache_root = ROOT / '.build/frontend'
    cache_root.mkdir(parents=True, exist_ok=True)
    cache = cache_root / identity
    preparations = manifest.get('frontend_prepare', [])
    if preparations:
        # Public extension assets are also needed by staging previews and tests.
        run(['npm', 'ci', '--ignore-scripts', '--cache', str(ROOT / '.build/npm-cache')], ui)
        for script in preparations:
            run(['node', str(relative(script))], ui)
    if cache.exists():
        expected = json.loads((cache / 'files.json').read_text())
        if tree_manifest(cache / 'dist') != expected:
            raise ValueError('frontend cache checksum mismatch')
    else:
        if not preparations:
            run(['npm', 'ci', '--ignore-scripts', '--cache', str(ROOT / '.build/npm-cache')], ui)
        run(['npm', 'run', 'build'], ui)
        with tempfile.TemporaryDirectory(prefix='.frontend-', dir=cache_root) as directory:
            scratch = Path(directory)
            shutil.copytree(ui / 'dist', scratch / 'dist')
            (scratch / 'files.json').write_text(json.dumps(tree_manifest(scratch / 'dist'), sort_keys=True) + '\n')
            if not cache.exists():
                scratch.rename(cache)
    target = stage / 'src/dante/pkg/report_visualizer/build'
    if target.exists():
        shutil.rmtree(target)
    shutil.copytree(cache / 'dist', target)
    for script in manifest.get('frontend_embed', []):
        script_path = stage / relative(script)
        run(['node', str(script_path), '--embed'], script_path.parent.parent)
    record = json.loads((stage / 'build-manifest.json').read_text())
    record['artifacts']['visualizer'] = {'sha256': fingerprint(tree_manifest(target)), 'source_sha256': identity}
    destinations = [target]
    for build in manifest.get('frontend_builds', []):
        artifact = build['artifact']
        if not isinstance(artifact, str) or not artifact or artifact in record['artifacts'] or artifact in ('docs', 'binary', 'image', 'buildkit_metadata'):
            raise ValueError('frontend artifact destination conflict')
        stream = stage / relative(build['directory'])
        stream_identity = fingerprint(tree_manifest(stream))
        stream_cache = cache_root / ('extension-' + stream_identity)
        if not stream_cache.exists():
            run(['npm', 'ci', '--ignore-scripts', '--cache', str(ROOT / '.build/npm-cache')], stream)
            run(['npm', 'run', 'build'], stream)
            with tempfile.TemporaryDirectory(prefix='.frontend-extension-', dir=cache_root) as directory:
                scratch = Path(directory)
                shutil.copytree(stream / relative(build.get('output', 'dist')), scratch / 'dist')
                (scratch / 'files.json').write_text(json.dumps(tree_manifest(scratch / 'dist'), sort_keys=True) + '\n')
                if not stream_cache.exists():
                    scratch.rename(stream_cache)
        if tree_manifest(stream_cache / 'dist') != json.loads((stream_cache / 'files.json').read_text()):
            raise ValueError('stream frontend cache checksum mismatch')
        stream_target = stage / relative(build['embed'])
        if any(stream_target == previous or stream_target in previous.parents or previous in stream_target.parents for previous in destinations):
            raise ValueError('frontend embed destination conflict')
        destinations.append(stream_target)
        if stream_target.exists():
            shutil.rmtree(stream_target)
        shutil.copytree(stream_cache / 'dist', stream_target)
        record['artifacts'][artifact] = {'sha256': fingerprint(tree_manifest(stream_target)), 'source_sha256': stream_identity}
    if code_inputs() != original_code:
        raise ValueError('frontend builds must not rewrite Go source or module inputs')
    (stage / 'build-manifest.json').write_text(json.dumps(record, indent=2, sort_keys=True) + '\n')


def format_sources():
    paths = list((ROOT / 'engine/src/dante').rglob('*.go'))
    for blueprint in (ROOT / 'blueprints').iterdir():
        if not (blueprint / 'blueprint.yaml').is_file():
            continue
        _, manifest = read_blueprint(ROOT, blueprint.name)
        for mount in manifest['mounts']:
            source = blueprint / relative(mount['source'])
            if source.is_file() and source.suffix == '.go':
                paths.append(source)
            elif source.is_dir():
                paths.extend(source.rglob('*.go'))
    # Imported component snapshots keep their upstream formatting.
    paths = [str(path) for path in sorted(set(paths)) if 'assets' not in path.relative_to(ROOT).parts]
    for index in range(0, len(paths), 100):
        run(['gofmt', '-w', *paths[index:index + 100]], ROOT)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('operation', choices=('build', 'test', 'vet', 'frontend', 'docs', 'fmt', 'container'))
    parser.add_argument('distribution', nargs='?', default='engine')
    parser.add_argument('--local-engine', action='store_true', help='Compatibility alias; all builds use checkout engine source')
    parser.add_argument('--output', type=Path, help='Owned disposable staging directory')
    parser.add_argument('--platform', default='native', help='native, linux/amd64 or linux/arm64')
    args = parser.parse_args()
    if args.platform == 'native':
        args.platform = 'linux/arm64' if os.uname().machine.lower() in ('arm64', 'aarch64') else 'linux/amd64'
    if args.operation == 'fmt':
        format_sources()
        return
    manifest = {'name': 'engine'} if args.distribution == 'engine' else read_blueprint(ROOT, args.distribution)[1]
    output = None if args.operation in ('build', 'container') else ROOT / '.build/checks' / args.distribution / args.operation
    if args.output is not None:
        output = args.output
    stage = assemble(args.distribution, output=output, local_engine=args.local_engine)
    configuration = stage / ('docs/mkdocs.yml' if args.distribution == 'engine' else 'docs/blueprints/' + args.distribution + '/mkdocs.yml')
    if args.distribution != 'engine':
        # Keep generated build configuration outside the documentation source.
        source = configuration.read_text().replace('docs_dir: .\n', 'docs_dir: ' + json.dumps(str(configuration.parent)) + '\n')
        configuration = stage / '.dante/docs-build.yml'
        configuration.write_text(source)
    if args.operation == 'docs':
        run(['mkdocs', 'build', '--strict', '--config-file', str(configuration), '--site-dir', str(stage / 'site')], ROOT)
        return
    frontend(stage, json.loads((stage / '.dante/blueprint-input.json').read_text()))
    module = stage / 'src/dante'
    if args.operation in ('build', 'container'):
        run(['mkdocs', 'build', '--strict', '--config-file', str(configuration), '--site-dir', str(module / 'pkg/report_visualizer/build/docs')], ROOT)
        record = json.loads((stage / 'build-manifest.json').read_text())
        record['tools'] = {name: subprocess.check_output(command, cwd=module, env=go_environment(module), text=True).strip() for name, command in {'go': ['go', 'version'], 'node': ['node', '--version'], 'npm': ['npm', '--version']}.items()}
        record['artifacts']['docs'] = {'sha256': fingerprint(tree_manifest(module / 'pkg/report_visualizer/build/docs'))}
        (stage / 'build-manifest.json').write_text(json.dumps(record, indent=2, sort_keys=True) + '\n')
        if args.operation == 'container':
            from container_build import build_container
            declaration = json.loads((stage / 'container/inputs.json').read_text()) if args.distribution == 'engine' else manifest['container']
            print(build_container(stage, declaration, args.platform))
            return
        binary = stage / 'bin/dante'
        binary.parent.mkdir(exist_ok=True)
        run(['go', 'build', '-trimpath', '-buildvcs=false', '-o', str(binary), '.'], module)
        shutil.copy2(binary, module / 'dante')
        record = json.loads((stage / 'build-manifest.json').read_text())
        record['artifacts']['binary'] = {'sha256': sha256(binary), 'path': 'bin/dante'}
        (stage / 'build-manifest.json').write_text(json.dumps(record, indent=2, sort_keys=True) + '\n')
        print(binary)
    elif args.operation in ('test', 'vet'):
        run(['go', args.operation, './...'], module)
    elif args.operation == 'docs':
        run(['mkdocs', 'build', '--strict', '--config-file', str(stage / 'docs/mkdocs.yml'), '--site-dir', str(stage / 'site')], stage)


if __name__ == '__main__':
    main()
