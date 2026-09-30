# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Bound model-visible REST output while retaining sanitized evidence privately."""

from collections import Counter
import json
import os
from pathlib import Path


DEFAULT_FIELDS = (
    'id', 'name', 'status', 'state', 'siteId', 'siteIds', 'tenantId', 'tenantOrg',
    'infrastructureProviderOrg', 'instanceTypeId', 'machineId', 'controllerMachineId',
    'allocationId', 'vpcId', 'prefix', 'prefixLength', 'cidr', 'ipBlockId',
    'health', 'conditions',
)
MAX_PREVIEW = 12000


def add_output_arguments(parser):
    parser.add_argument('--compact', action='store_true', help='Print a bounded projection; requires --output')
    parser.add_argument('--output', type=Path, help='New absolute file for full sanitized evidence (0600)')
    parser.add_argument('--fields', help='Comma-separated fields or dotted paths in each resource')
    parser.add_argument('--limit', type=int, default=10, help='Maximum preview records (1-100, default 10)')


def validate_output_arguments(parser, args):
    if not 1 <= args.limit <= 100:
        parser.error('--limit must be between 1 and 100')
    if args.compact and not args.output:
        parser.error('--compact requires --output to retain full evidence')
    if args.fields and not args.compact:
        parser.error('--fields requires --compact')
    if args.fields and (len(args.fields.split(',')) > 30 or
                        any(not part or len(part) > 128 for part in args.fields.split(','))):
        parser.error('--fields requires 1-30 nonempty field paths of at most 128 characters')
    if args.output and (not args.output.is_absolute() or args.output.exists() or args.output.is_symlink()):
        parser.error('--output must be a new absolute path')


def bounded(value, depth=0):
    if isinstance(value, str) and len(value) > 240:
        return {'preview': value[:240], 'omittedCharacters': len(value) - 240}
    if isinstance(value, (dict, list)) and depth >= 2:
        return {'omittedValues': len(value), 'type': type(value).__name__}
    if isinstance(value, dict):
        result = {key: bounded(item, depth + 1) for key, item in list(value.items())[:8]}
        if len(value) > 8:
            result['_omittedKeys'] = len(value) - 8
        return result
    if isinstance(value, list):
        return {'items': [bounded(item, depth + 1) for item in value[:3]],
                'omittedItems': max(0, len(value) - 3)}
    return value


def project(record, fields):
    if not isinstance(record, dict):
        return bounded(record)
    result = {}
    for field in fields:
        value = record
        for part in field.split('.'):
            if not isinstance(value, dict) or part not in value:
                break
            value = value[part]
        else:
            result[field] = bounded(value)
    return result


def compact_result(result, fields=DEFAULT_FIELDS, limit=10):
    """Projection affects data only: never change coverage, errors or request records."""
    output = {key: value for key, value in result.items() if key != 'data'}
    if 'data' not in result:
        return output
    data = result['data']
    records = data if isinstance(data, list) else [data]
    rows = []
    for record in records[:limit]:
        row = project(record, fields)
        if len(json.dumps(rows + [row])) > MAX_PREVIEW:
            break
        rows.append(row)
    output['data'] = rows if isinstance(data, list) else (rows[0] if rows else None)
    counts = Counter()
    for record in records:
        state = record.get('status', record.get('state')) if isinstance(record, dict) else None
        counts[state if isinstance(state, str) and len(state) <= 80 else 'unknown'] += 1
    # Avoid converting arbitrary/high-cardinality status text into another large payload.
    status_counts = dict(counts.most_common(20))
    output['preview'] = {
        'collectedRecords': len(records), 'shownRecords': len(rows),
        'omittedRecords': len(records) - len(rows), 'fields': list(fields),
        'statusCounts': status_counts, 'otherStatusRecords': sum(counts.values()) - sum(status_counts.values()),
        'availableFields': sorted({key for record in records if isinstance(record, dict)
                                   for key in record if len(key) <= 100})[:40],
        'note': 'Projected preview; nested values may be shortened. Full evidence is in evidenceFile. '
                'Counts describe collected records; complete describes collection coverage, not displayed rows.',
    }
    return output


def emit_result(result, args):
    """Call only with an already sanitized reader result."""
    if args.output:
        args.output.parent.mkdir(parents=True, exist_ok=True, mode=0o700)
        descriptor = os.open(args.output, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
        with os.fdopen(descriptor, 'w') as stream:
            json.dump(result, stream, indent=2)
            stream.write('\n')
    output = compact_result(result, args.fields.split(',') if args.fields else DEFAULT_FIELDS,
                            args.limit) if args.compact else dict(result)
    if args.output:
        output['evidenceFile'] = str(args.output)
    print(json.dumps(output, indent=2))
