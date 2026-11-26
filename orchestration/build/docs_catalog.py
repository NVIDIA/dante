#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Build the shared documentation catalog without writing into canonical docs."""
import json
import shutil
import subprocess
from assemble import ROOT

if __name__ == '__main__':
    output = ROOT / '.build/catalog'
    output.mkdir(parents=True, exist_ok=True)
    sources = output / 'docs'
    if sources.exists():
        shutil.rmtree(sources)
    sources.mkdir()
    for relative in ('index.md', 'getting-started.md', 'migration/project-structure.md'):
        target = sources / relative
        target.parent.mkdir(parents=True, exist_ok=True)
        shutil.copy2(ROOT / 'docs' / relative, target)
    configuration = output / 'mkdocs.yml'
    text = (ROOT / 'docs/mkdocs.yml').read_text().replace('docs_dir: .\n', 'docs_dir: ' + json.dumps(str(sources)) + '\n')
    configuration.write_text(text)
    subprocess.run(['mkdocs', 'build', '--strict', '--config-file', str(configuration), '--site-dir', str(output / 'site')], check=True)
