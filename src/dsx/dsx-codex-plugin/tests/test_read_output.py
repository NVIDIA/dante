# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Compact previews preserve complete private evidence and collection semantics."""

import argparse
from contextlib import redirect_stdout, redirect_stderr
import io
import json
from pathlib import Path
import sys
import tempfile
import unittest
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / 'scripts'))
import read_output
import nico_read
import dsx_service_read


class OutputTests(unittest.TestCase):
    def test_large_partial_inventory_retains_evidence_and_coverage(self):
        records = [{'id': str(i), 'status': 'Error' if i == 79 else 'Ready',
                    'inventory': {'details': 'x' * 20000}} for i in range(80)]
        result = {'data': records, 'complete': False, 'error': 'Page failed', 'pages': 2,
                  'observation': {'requests': [{'path': '/machines', 'query': {'pageNumber': 3},
                                                'outcome': 'failed'}]}}
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / 'evidence.json'
            args = argparse.Namespace(compact=True, output=path, fields=None, limit=10)
            stdout = io.StringIO()
            with redirect_stdout(stdout):
                read_output.emit_result(result, args)
            output = json.loads(stdout.getvalue())
            self.assertEqual(result, json.loads(path.read_text()))
            self.assertEqual(0o600, path.stat().st_mode & 0o777)
            self.assertFalse(output['complete'])
            self.assertEqual(result['error'], output['error'])
            self.assertEqual(result['observation'], output['observation'])
            self.assertEqual({'Ready': 79, 'Error': 1}, output['preview']['statusCounts'])
            self.assertEqual(70, output['preview']['omittedRecords'])
            self.assertLess(len(stdout.getvalue()), 5000)
            with self.assertRaises(FileExistsError):
                read_output.emit_result(result, args)
            self.assertEqual(result, json.loads(path.read_text()))

    def test_projection_and_nested_omissions_are_explicit(self):
        result = {'data': {'id': 'x', 'health': {'message': 'a' * 1000},
                           'nested': {'items': list(range(1000))}}, 'complete': True}
        output = read_output.compact_result(result, ['id', 'health.message', 'nested.items', 'missing'])
        self.assertEqual('x', output['data']['id'])
        self.assertNotIn('missing', output['data'])
        self.assertEqual(760, output['data']['health.message']['omittedCharacters'])
        self.assertEqual(997, output['data']['nested.items']['omittedItems'])
        self.assertTrue(output['complete'])

    def test_output_validation_precedes_authentication(self):
        for options in (['--compact'], ['--compact', '--output', 'relative.json'],
                        ['--limit', '0'], ['--fields', 'id']):
            with self.subTest(options=options), patch.object(nico_read, 'load_connection') as load:
                with redirect_stderr(io.StringIO()), self.assertRaises(SystemExit):
                    nico_read.main(['rest', 'site', *options])
                load.assert_not_called()

    def test_default_cli_output_preserves_full_data(self):
        result = {'data': [{'arbitrary': 'full details'}], 'complete': True}
        with patch.object(nico_read, 'load_connection', return_value=('lab', {})), \
                patch.object(nico_read.Reader, 'rest', return_value=result), redirect_stdout(io.StringIO()) as out:
            self.assertEqual(0, nico_read.main(['rest', 'site']))
        self.assertEqual(result, json.loads(out.getvalue()))

    def test_service_cli_compact_failure_is_not_empty_success(self):
        result = {'data': [], 'complete': False, 'error': 'HTTP 403', 'requests': []}
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / 'failed.json'
            with patch.object(dsx_service_read, 'load_service', return_value=('lab', {})), \
                    patch.object(dsx_service_read.ServiceReader, 'read', return_value=result), \
                    redirect_stdout(io.StringIO()) as out:
                code = dsx_service_read.main('launchlayer', ['--service', 'tenant-mgmt', '--path',
                    '/v1/tenants', '--all', '--compact', '--output', str(path)])
            self.assertEqual(1, code)
            self.assertFalse(json.loads(out.getvalue())['complete'])
            self.assertEqual(result, json.loads(path.read_text()))

    def test_request_record_retains_actual_pages_and_failed_attempt(self):
        profile = {'rest': {'base_url': 'https://example.test/gateway', 'org': 'example', 'api_name': 'nico'}}
        reader = nico_read.Reader(profile)
        response = ([{'id': 'm1'}], {'X-Pagination': json.dumps({'pageNumber': 1, 'pageSize': 1, 'total': 2})})
        with patch.object(reader, 'headers', return_value={}), patch.object(nico_read, 'http_json',
                side_effect=[response, nico_read.ReadError('HTTP 403')]):
            result = reader.rest('machine', {'siteId': 'test-site', 'pageSize': 1}, True)
        requests = result['observation']['requests']
        self.assertEqual([1, 2], [r['query']['pageNumber'] for r in requests])
        self.assertEqual(['received', 'failed'], [r['outcome'] for r in requests])
        self.assertEqual('/gateway/v2/org/example/nico/machine', requests[0]['path'])
        self.assertEqual('test-site', requests[1]['query']['siteId'])
        self.assertFalse(result['complete'])


if __name__ == '__main__':
    unittest.main()
