# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Run only the agreed existing cases and retain the actual pytest exit code."""
from pathlib import Path
import json
import os
import subprocess
import sys

from lib.common.sp15_oidc import bearer_token

os.environ['NICO_TOKEN'] = bearer_token()
os.environ['NICOCLI_AUTH_TOKEN'] = 'configured-client-credentials'
all_cases = Path('nico-acceptance-tests.txt').read_text().splitlines()
assert len(all_cases) == len(set(all_cases)) == 165
cases = sys.argv[1:] or all_cases
assert len(cases) == len(set(cases)) and set(cases) <= set(all_cases)
# Bound retained cases independently from the workflow deadline.
test_timeout = int(os.environ.get('NICO_QA_TEST_TIMEOUT_SECONDS', '900'))
assert test_timeout > 0
artifacts = Path('/artifacts')
artifacts.mkdir(parents=True, exist_ok=True)
(artifacts / 'requested-test-cases.json').write_text(json.dumps(cases, indent=2))
result = subprocess.call([
    'uv', 'run', 'pytest', *cases,
    '--color=no', '--tb=short', '-rA', f'--timeout={test_timeout}', '--timeout-method=signal',
    '-o', 'log_cli=true', '-o', 'log_cli_level=INFO',
    '--junitxml=/artifacts/junit-test-report.xml',
])
(artifacts / 'pytest-exit-code.txt').write_text(str(result) + '\n')
raise SystemExit(result)
