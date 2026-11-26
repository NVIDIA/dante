#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Run scoped regression checks against an already built distribution."""
import argparse
import json
from pathlib import Path
import subprocess
from assemble import ROOT, go_environment, relative


def run(command, cwd):
    subprocess.run(command, cwd=cwd, env=go_environment(cwd), check=True)


def checks(name, *, browser=False, workspaces=False):
    stage = ROOT / '.build' / name
    module = stage / 'src/dante'
    if not (stage / 'build-manifest.json').is_file():
        raise ValueError('build the selected distribution before checking it')
    if workspaces:
        fixtures = stage / 'ci/workspaces'
        if fixtures.is_dir():
            for workspace in sorted(fixtures.iterdir()):
                if workspace.is_dir() and list(workspace.glob('dante*.yaml')):
                    run(['env', 'DANTE_BIN=' + str(stage / 'bin/dante'), 'bash', 'ci/validate-workspaces.sh', 'ci/workspaces/' + workspace.name], stage)
        if name == 'dsx':
            run(['bash', 'ci/check-dsx-nico-snapshot.sh'], stage)
            run(['env', 'DANTE_BIN=' + str(stage / 'bin/dante'), 'bash', 'ci/check-rms-stratumsim-workspace.sh'], stage)
        return
    for command in (['go', 'mod', 'verify'], ['go', 'vet', './...'], ['go', 'test', './...']):
        run(command, module)
    ui = stage / 'src/report-visualizer'
    run(['npm', 'ci', '--ignore-scripts', '--cache', str(ROOT / '.build/npm-cache')], ui)
    declarations = json.loads((stage / '.dante/blueprint-input.json').read_text())
    for script in declarations.get('frontend_prepare', []):
        run(['node', script], ui)
    run(['npm', 'run', 'lint'], ui)
    for declaration in declarations.get('frontend_builds', []):
        project = stage / relative(declaration['directory'])
        run(['npm', 'ci', '--ignore-scripts', '--cache', str(ROOT / '.build/npm-cache')], project)
        run(['npm', 'run', 'lint'], project)
    if name == 'dsx':
        nico = stage / 'src/dsx/nico-ui'
        run(['npm', 'run', 'check'], nico)
        run(['npm', 'test'], nico)
        run(['python3', '-m', 'unittest', 'discover', '-s', 'tests', '-v'], stage / 'src/dsx/dsx-codex-plugin')
        run(['python3', '-m', 'unittest', 'discover', '-s', 'src/skills/dsx/generate-nico-microk8s-workspace/scripts', '-p', 'test*.py', '-v'], stage)
    if browser:
        run(['npx', 'playwright', 'install', '--with-deps', 'chromium'], ui)
        if (ui / 'tests').is_dir() and list((ui / 'tests').glob('*.spec.*')):
            run(['npx', 'playwright', 'test'], ui)
        if name == 'dsx':
            run(['npm', 'ci', '--ignore-scripts', '--cache', str(ROOT / '.build/npm-cache')], nico)
            run(['npm', 'run', 'test:e2e'], nico)


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('distribution')
    parser.add_argument('--browser', action='store_true')
    parser.add_argument('--workspaces', action='store_true')
    args = parser.parse_args()
    checks(args.distribution, browser=args.browser, workspaces=args.workspaces)
