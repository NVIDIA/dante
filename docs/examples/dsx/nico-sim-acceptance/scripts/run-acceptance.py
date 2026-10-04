# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Run only the agreed existing cases and retain the actual pytest exit code."""
from pathlib import Path
import hashlib
import json
import os
import subprocess
import sys

from lib.common.sp15_oidc import bearer_token

manifest = Path('nico-acceptance-tests.txt')
scope = json.loads(Path('nico-acceptance-scope.json').read_text())
assert scope['name'] in {'retained-165', 'original-193'}
assert scope['count'] == int(scope['name'].rsplit('-', 1)[1])
assert hashlib.sha256(manifest.read_bytes()).hexdigest() == scope['sha256']
all_cases = manifest.read_text().splitlines()
assert len(all_cases) == len(set(all_cases)) == scope['count']
cases = sys.argv[1:] or all_cases
assert len(cases) == len(set(cases)) and set(cases) <= set(all_cases)
# Bound cases independently from the workflow deadline, before authentication.
test_timeout = int(os.environ.get('NICO_QA_TEST_TIMEOUT_SECONDS', '900'))
assert test_timeout > 0
os.environ['NICO_TOKEN'] = bearer_token()
os.environ['NICOCLI_AUTH_TOKEN'] = 'configured-client-credentials'
artifacts = Path('/artifacts')
artifacts.mkdir(parents=True, exist_ok=True)
(artifacts / 'requested-test-cases.json').write_text(json.dumps(cases, indent=2))
(artifacts / 'acceptance-scope.json').write_text(json.dumps(scope, indent=2) + '\n')
result = subprocess.call([
    'uv', 'run', 'pytest', *cases,
    '--color=no', '--tb=short', '-rA', f'--timeout={test_timeout}', '--timeout-method=signal',
    '-o', 'log_cli=true', '-o', 'log_cli_level=INFO',
    '--junitxml=/artifacts/junit-test-report.xml',
])
(artifacts / 'pytest-exit-code.txt').write_text(str(result) + '\n')
raise SystemExit(result)
