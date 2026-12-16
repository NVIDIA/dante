#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Assemble the selected checkout's engine and blueprint, preserving Go destinations."""
from __future__ import annotations

import argparse
from functools import lru_cache
import hashlib
import json
import os
import re
from pathlib import Path, PurePosixPath
import shutil
import subprocess
import sys
import tempfile

ROOT = Path(__file__).resolve().parents[1]
REPOSITORY_ROOT = ROOT.parent
LEGAL_INPUTS = ('LICENSE', 'LICENSES', 'CONTRIBUTING.md', 'THIRD_PARTY_NOTICE', 'SECURITY.md', 'BRANDING.md', 'CODE_OF_CONDUCT.md')
CONTRACT = ('workflows', 'tasks', 'lib', 'docs', 'assets', 'container', 'ui', 'skills', 'examples', 'tests')


def repository_root(source_root):
    source_root = Path(source_root).resolve()
    return source_root.parent if source_root.name == 'orchestration' else source_root


def sha256(path):
    with path.open('rb') as source:
        return hashlib.file_digest(source, 'sha256').hexdigest()


def relative(value):
    if not isinstance(value, str) or not value or '\\' in value:
        raise ValueError('invalid relative path')
    path = PurePosixPath(value)
    if path.is_absolute() or any(part in ('..', '.git') for part in path.parts):
        raise ValueError('unsafe assembly path: ' + value)
    return Path(path)


@lru_cache(maxsize=4)
def checkout_sources(root):
    result = subprocess.run(['git', '-C', str(root), 'ls-files', '--cached', '--others', '--exclude-standard', '-z', '--', 'engine', 'blueprints'], capture_output=True)
    if result.returncode:
        return None
    return frozenset(item.decode() for item in result.stdout.split(b'\0') if item)


def source_candidates(root):
    try:
        relative_root = root.resolve().relative_to(ROOT)
    except ValueError:
        return None
    if not relative_root.parts or relative_root.parts[0] not in ('engine', 'blueprints'):
        return None
    allowed = checkout_sources(ROOT)
    if allowed is None:
        return None
    prefix = relative_root.as_posix() + '/'
    return [ROOT / name for name in sorted(allowed) if name.startswith(prefix)]


def reject_source_symlinks(path):
    if path.is_symlink():
        raise ValueError('symlink is not an assembly input: ' + str(path))
    try:
        source = path.relative_to(ROOT)
    except ValueError:
        return
    if source.parts and source.parts[0] in ('engine', 'blueprints'):
        for parent in path.parents:
            if parent == ROOT:
                break
            if parent.is_symlink():
                raise ValueError('symlink is not an assembly input: ' + str(parent))


def files(root, *, include_ignored=False):
    root = root.absolute()
    if root.name == '.env' or '.dante-private' in root.parts:
        raise ValueError('private runtime state is not an assembly input')
    reject_source_symlinks(root)
    if root.is_file():
        candidates = source_candidates(root.parent)
        if not include_ignored and candidates is not None and root not in candidates:
            raise ValueError('ignored local artifact must be an explicitly checksummed dependency: ' + str(root))
        yield root
        return
    if not root.is_dir():
        raise ValueError('missing assembly input: ' + str(root))
    candidates = source_candidates(root)
    for path in candidates if candidates is not None else sorted(root.rglob('*')):
        if any(part in ('__pycache__', '.git', 'node_modules', '.terraform', '.venv', '.cache') for part in path.relative_to(root).parts):
            continue
        if path.name == '.env' or '.dante-private' in path.relative_to(root).parts:
            raise ValueError('private runtime state is not an assembly input')
        if path.name == '.DS_Store':
            continue
        reject_source_symlinks(path)
        if path.is_file() and not any(part in ('__pycache__', '.git', 'node_modules') for part in path.relative_to(root).parts):
            yield path


def copy_file(source, destination):
    if destination.exists():
        raise ValueError('assembly destination conflict: ' + str(destination))
    destination.parent.mkdir(parents=True, exist_ok=True)
    shutil.copy2(source, destination)


def copy(source, target, *, include_ignored=False):
    source = source.absolute()
    for path in files(source, include_ignored=include_ignored):
        copy_file(path, target / path.relative_to(source) if source.is_dir() else target)


def mount_files(source, mount):
    if 'file_list' not in mount:
        yield from files(source)
        return
    available = set(files(source))
    manifest = source / relative(mount['file_list'])
    if manifest not in available:
        raise ValueError('missing mount file list: ' + str(manifest))
    entries = json.loads(manifest.read_text())
    if not isinstance(entries, list):
        raise ValueError('mount file list must be a JSON array: ' + str(manifest))
    for entry in entries:
        path = source / relative(entry)
        if path not in available:
            raise ValueError('missing mount file: ' + str(path))
        yield path


def tree_manifest(root):
    root = root.absolute()
    return {path.relative_to(root).as_posix(): sha256(path) for path in files(root)}


def fingerprint(value):
    return hashlib.sha256(json.dumps(value, sort_keys=True, separators=(',', ':')).encode()).hexdigest()


def read_blueprint(root, name, source=None):
    if not name or '/' in name or '\\' in name or name in ('.', '..'):
        raise ValueError('invalid blueprint name')
    source = source if source is not None else root / 'blueprints' / name
    manifest = json.loads((source / 'blueprint.yaml').read_text())
    schema = json.loads((ROOT / 'build/schemas/blueprint.schema.json').read_text())
    if set(manifest) - set(schema['properties']):
        raise ValueError('unknown blueprint manifest fields')
    if manifest.get('schema_version') != 1 or manifest.get('name') != name:
        raise ValueError('invalid blueprint identity or schema version')
    for folder in CONTRACT:
        if not (source / folder).is_dir():
            raise ValueError('missing blueprint contract directory: ' + folder)
    if not isinstance(manifest.get('mounts'), list):
        raise ValueError('blueprint must declare mounts')
    for mount in manifest['mounts']:
        source_path = relative(mount['source'])
        relative(mount['destination'])
        # Components can own their container recipes under <component>/container.
        component_container = len(source_path.parts) >= 3 and source_path.parts[1] == 'container'
        if source_path.parts[0] not in CONTRACT and not component_container:
            raise ValueError('mount is outside the blueprint contract')
    return source, manifest


def blueprint_closure(root, name, trail=()):
    if name in trail:
        raise ValueError('blueprint dependency cycle: ' + ' -> '.join((*trail, name)))
    source, manifest = read_blueprint(root, name)
    result = []
    for dependency in manifest.get('blueprint_dependencies', []):
        if not isinstance(dependency, dict) or set(dependency) != {'name'}:
            raise ValueError('blueprint dependencies require only a checkout blueprint name')
        selected = blueprint_closure(root, dependency['name'], (*trail, name))
        result.extend(selected)
    result.append((source, manifest))
    names = [item['name'] for _, item in result]
    if len(set(names)) != len(names):
        raise ValueError('duplicate blueprint dependency')
    return result


def combined_registration(selected):
    result = {'name': selected[-1][1]['name'], 'configuration': {}, 'hooks': {},
              'ui': [], 'ui_links': [], 'stats_panels': [], 'visualizer_fields': [],
              'frontend_prepare': [], 'frontend_embed': [], 'frontend_builds': [], 'go_require': {}, 'go_sum': [], 'frontend_dependencies': {}, 'frontend_packages': {}, 'legacy_workflows': {}}
    for _, manifest in selected:
        for name, tasks in manifest.get('legacy_workflows', {}).items():
            if name in result['legacy_workflows'] and result['legacy_workflows'][name] != tasks:
                raise ValueError('legacy workflow declaration conflict')
            result['legacy_workflows'][name] = tasks
        for key in ('frontend_dependencies', 'frontend_packages'):
            for name, value in manifest.get(key, {}).items():
                if name in result[key] and result[key][name] != value:
                    raise ValueError('conflicting frontend dependency: ' + name)
                result[key][name] = value
        for module, version in manifest.get('go_require', {}).items():
            if module in result['go_require'] and result['go_require'][module] != version:
                raise ValueError('conflicting Go dependency versions: ' + module)
            result['go_require'][module] = version
        result['go_sum'].extend(manifest.get('go_sum', []))
        for key in ('ui', 'ui_links', 'stats_panels', 'visualizer_fields', 'frontend_prepare', 'frontend_embed', 'frontend_builds'):
            result[key].extend(manifest.get(key, []))
        for key, names in manifest.get('hooks', {}).items():
            result['hooks'].setdefault(key, []).extend(names)
        for slot, configuration in manifest.get('configuration', {}).items():
            target = result['configuration'].setdefault(slot, {'imports': {}, 'types': {}})
            for alias, path in configuration.get('imports', {}).items():
                if alias in target['imports'] and target['imports'][alias] != path:
                    raise ValueError('blueprint configuration import conflict')
                target['imports'][alias] = path
            for name, fields in configuration.get('types', {}).items():
                target['types'][name] = target['types'].get(name, '') + fields
    return result


def go_environment(module):
    environment = dict(os.environ)
    environment.pop('GOROOT', None)
    module_file = module / 'go.mod'
    if module_file.is_file() and 'GOTOOLCHAIN' not in environment:
        selected = re.search(r'^toolchain (go[0-9.]+)$', module_file.read_text(), re.M)
        if selected:
            # Nested modules may declare a newer compiler than the engine.
            # Retain the selected baseline without disabling Go's module switch.
            environment['GOTOOLCHAIN'] = selected.group(1) + '+auto'
    return environment


def generate(stage, blueprint, manifest):
    """Only engine-owned generators write their reserved generated outputs."""
    extension_generator = stage / 'tools/generate_extensions.py'
    if extension_generator.exists():
        declarations = stage / '.dante/blueprint-input.json'
        if declarations.exists():
            raise ValueError('generated blueprint declaration destination conflict')
        declarations.write_text(json.dumps(manifest, sort_keys=True) + '\n')
        subprocess.run([sys.executable, str(extension_generator), '--stage', str(stage), '--declarations', str(declarations)], check=True)
    module = stage / 'src/dante'
    generator = module / 'scripts/generate_workflow_config.go'
    if generator.exists():
        result = subprocess.run(['go', 'run', str(generator)], cwd=module, capture_output=True, text=True, env=go_environment(module))
        if result.returncode:
            raise RuntimeError('task/configuration generation failed:\n' + result.stdout + result.stderr)
    if manifest.get('go_require'):
        arguments = []
        baseline = json.loads(subprocess.check_output(['go', 'mod', 'edit', '-json'], cwd=module, env=go_environment(module), text=True))
        engine_requirements = {entry['Path']: entry['Version'] for entry in baseline.get('Require', [])}
        for dependency, version in sorted(manifest['go_require'].items()):
            if not version.startswith('v') or any(character.isspace() for character in dependency + version):
                raise ValueError('Go dependencies require exact module versions')
            if dependency in engine_requirements and engine_requirements[dependency] != version:
                raise ValueError('Go dependency conflicts with the selected engine: ' + dependency)
            arguments.append('-require=' + dependency + '@' + version)
        subprocess.run(['go', 'mod', 'edit', *arguments], cwd=module, check=True,
                       env=go_environment(module))
        sums = (module / 'go.sum').read_text().splitlines()
        by_identity = {}
        for line in [*sums, *manifest.get('go_sum', [])]:
            fields = line.split()
            if len(fields) != 3 or not fields[2].startswith('h1:'):
                raise ValueError('invalid Go checksum declaration')
            identity = tuple(fields[:2])
            if identity in by_identity and by_identity[identity] != line:
                raise ValueError('Go checksum conflict')
            by_identity[identity] = line
        (module / 'go.sum').write_text('\n'.join(sorted(by_identity.values())) + '\n')
    registration = {'schema_version': 1, 'blueprint': manifest['name'],
                    'ui': manifest.get('ui', []), 'configuration': manifest.get('configuration', {})}
    target = stage / 'blueprint-registration.json'
    if target.exists():
        raise ValueError('registration destination conflict')
    target.write_text(json.dumps(registration, indent=2, sort_keys=True) + '\n')


def assemble(name, *, root=ROOT, output=None, local_engine=False):
    # local_engine remains accepted for existing build scripts. All builds now
    # use engine and dependency source from the same selected Git checkout.
    root = root.resolve()
    checkout_sources.cache_clear()
    if name == 'engine':
        blueprint, manifest = root / 'engine', {'name': 'engine', 'mounts': []}
        selected = [(blueprint, manifest)]
    else:
        selected = blueprint_closure(root, name)
        blueprint, manifest = selected[-1]
    destination = Path(output).resolve() if output else root / '.build' / name
    if destination == root or destination in root.parents or (root in destination.parents and root / '.build' not in destination.parents):
        raise ValueError('assembly output must be external or inside .build/')
    if destination.exists() and not (destination / '.dante-assembly').is_file():
        raise ValueError('refusing to replace an unowned staging directory')
    before = tree_manifest(blueprint)
    engine_before = tree_manifest(root / 'engine')
    dependency_before = {item['name']: tree_manifest(source) for source, item in selected[:-1]}
    revision = git_revision(root)
    tags = git_tags(root)
    dirty = git_dirty(root)
    destination.parent.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(prefix='.dante-assemble-', dir=destination.parent) as directory:
        scratch = Path(directory)
        stage = scratch / 'stage'
        stage.mkdir()
        copy(root / 'engine', stage)
        legal_root = repository_root(root)
        for legal_name in LEGAL_INPUTS:
            if (legal_root / legal_name).exists():
                copy(legal_root / legal_name, stage / legal_name)
        if (root / 'docs/licenses').exists():
            copy(root / 'docs/licenses', stage / 'docs/licenses')
        engine = {'mode': 'checkout', 'sha256': fingerprint(engine_before)}
        for source_root, source_manifest in selected:
            for mount in source_manifest['mounts']:
                target = relative(mount['destination'])
                source = source_root / relative(mount['source'])
                for path in mount_files(source, mount):
                    destination_path = target / path.relative_to(source) if source.is_dir() else target
                    if destination_path.as_posix() in ('build-manifest.json', '.dante-assembly', 'blueprint-registration.json', 'src/dante/core/tasks-registry.go', 'src/dante/tasks/workflow.go'):
                        raise ValueError('reserved assembly destination conflict')
                    copy_file(path, stage / destination_path)
            if source_manifest.get('source_inputs'):
                from source_archives import restore_sources
                restore_sources(stage, source_manifest['source_inputs'])
        dependencies = []
        for dependency in manifest.get('dependencies', []):
            # Artifacts are explicit immutable inputs, never implicitly pulled by assembly.
            source = blueprint / relative(dependency['source'])
            if sha256(source) != dependency['sha256']:
                raise ValueError('dependency checksum mismatch: ' + dependency['name'])
            target = stage / relative(dependency['destination'])
            copy(source, target, include_ignored=True)
            if sha256(target) != dependency['sha256']:
                raise ValueError('dependency changed while staging: ' + dependency['name'])
            dependencies.append(dependency)
        registration = combined_registration(selected)
        generate(stage, blueprint, registration)
        checkout_sources.cache_clear()
        if tree_manifest(blueprint) != before:
            raise ValueError('blueprint source changed during assembly')
        if tree_manifest(root / 'engine') != engine_before:
            raise ValueError('engine source changed during assembly')
        for source, item in selected[:-1]:
            if tree_manifest(source) != dependency_before[item['name']]:
                raise ValueError('blueprint dependency source changed during assembly: ' + item['name'])
        if git_revision(root) != revision or git_tags(root) != tags:
            raise ValueError('Git release identity changed during assembly')
        record = {'schema_version': 1, 'blueprint': name, 'engine': engine,
                  'blueprint_sha256': fingerprint(before), 'blueprint_files': before,
                  'go_require': registration.get('go_require', {}), 'dependencies': dependencies, 'blueprint_dependencies': [{'name': item['name'], 'source_sha256': fingerprint(dependency_before[item['name']])} for source, item in selected[:-1]], 'source_revision': revision,
                  'source_tags': tags, 'files': tree_manifest(stage), 'artifacts': {}, 'source_dirty': dirty or git_dirty(root), 'publication_ready': False}
        (stage / 'build-manifest.json').write_text(json.dumps(record, indent=2, sort_keys=True) + '\n')
        (stage / '.dante-assembly').write_text('dante-assembly-v1\n')
        if destination.exists():
            shutil.rmtree(destination)
        stage.rename(destination)
    return destination


def git_dirty(root):
    result = subprocess.run(['git', '-C', str(root), 'status', '--porcelain'], text=True, capture_output=True)
    return bool(result.stdout.strip()) if result.returncode == 0 else True


def git_revision(root):
    result = subprocess.run(['git', '-C', str(root), 'rev-parse', 'HEAD'], text=True, capture_output=True)
    return result.stdout.strip() if result.returncode == 0 else None


def git_tags(root):
    result = subprocess.run(['git', '-C', str(root), 'tag', '--points-at', 'HEAD'], text=True, capture_output=True)
    return sorted(result.stdout.splitlines()) if result.returncode == 0 else []


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('blueprint')
    parser.add_argument('--output', type=Path)
    parser.add_argument('--local-engine', action='store_true', help='Compatibility alias; all builds use engine source from this checkout')
    args = parser.parse_args()
    print(assemble(args.blueprint, output=args.output, local_engine=args.local_engine))


if __name__ == '__main__':
    main()
