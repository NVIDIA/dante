# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Full request-shape validation; does not prove server-side or lab behavior."""
import json
import sys
from jsonschema import Draft202012Validator, FormatChecker
x=json.load(open(sys.argv[1] if len(sys.argv)>1 else '/tmp/dsx-contract-samples.json'));count=0
for sample in x['samples']:
 schema={**sample['schema'],'components':{'schemas':x['schemas']}}
 try:
  Draft202012Validator(schema,format_checker=FormatChecker()).validate(sample['body'])
 except Exception:
  print('FAILED:',sample['operation']);raise
 count+=1
print(f'{count} simulated request bodies pass JSON Schema shape/format checks. Backend semantics remain unverified.')
