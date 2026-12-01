# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Run after node tests/simulated-api.cjs; requires jsonschema."""
import json
from pathlib import Path
from jsonschema import Draft202012Validator, FormatChecker

payload = json.loads(Path('/tmp/dsx-sim-contract-cases.json').read_text())
count = 0
for case in payload['cases']:
    for kind, schema, body in [
        ('request', case.get('requestSchema'), case['input']['body']),
        ('response', case.get('schema'), case['response']['body']),
    ]:
        if not schema or (kind == 'request' and body is None):
            continue
        # Deliberately malformed request cases validate the returned error body.
        if kind == 'request' and case['response']['status'] >= 400:
            continue
        validator = Draft202012Validator(
            {**schema, 'components': {'schemas': payload['schemas']}},
            format_checker=FormatChecker(),
        )
        errors = list(validator.iter_errors(body))
        assert not errors, f"{case['id']} {kind}: " + '; '.join(
            f'{list(error.absolute_path)}: {error.message}' for error in errors
        )
        count += 1
print(f'PASS: {count} simulated request/response bodies match the pinned JSON Schemas, including format checks.')
