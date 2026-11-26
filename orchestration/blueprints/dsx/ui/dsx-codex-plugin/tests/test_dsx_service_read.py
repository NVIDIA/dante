# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Exercise service routing, scope, transport, and coverage without infrastructure."""
import copy
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import threading
import unittest
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / 'scripts'))
import dsx_service_read as client
from dsx_service_config import validate_services
from nico_connections import validate, summary


class ServiceReadTests(unittest.TestCase):
    def setUp(self):
        self.profile = {'base_url': 'http://127.0.0.1:12345', 'auth': {'type': 'none'},
                        'scope': 'deployment', 'org': 'test-org'}

    def reader(self, service='tenant-mgmt', product='launchlayer'):
        return client.ServiceReader(product, 'lab', service, self.profile)

    def test_service_only_and_existing_nico_profiles(self):
        services = {'tenant-mgmt': self.profile}
        validate({'services': services})
        profile = {'rest': {'base_url': 'https://nico.example.test', 'org': 'test-org'},
                   'auth': {'type': 'token_command', 'command': ['/credential-helper']},
                   'services': services}
        validate(profile)
        shown = summary('lab', profile, None)
        self.assertEqual(shown['services']['tenant-mgmt']['auth_type'], 'none')
        self.assertNotIn('/credential-helper', json.dumps(shown))

    def test_invalid_auth_endpoints_and_profile_fields(self):
        for change in ({'base_url': 'http://service.example.test'},
                       {'base_url': 'https://service.example.test'},
                       {'auth': {'type': 'bearer', 'token': 'example-fixture'}},
                       {'scope': 'all'}, {'scope': 'tenant', 'org': None},
                       {'ca_file': 'relative.pem'}, {'extra': True}):
            with self.subTest(change=change), self.assertRaises(ValueError):
                validate_services({'tenant-mgmt': {**self.profile, **change}})

    def test_exact_routes_and_non_uuid_identifiers(self):
        route, rule = client.select_route('launchlayer', 'tenant-mgmt', '/v1/tenants/settings')
        self.assertEqual(route, '/v1/tenants/settings')
        self.assertNotIn('org_path', rule)
        self.assertEqual(client.select_route('vmaas', 'vm-images', '/v1/vm-images/ubuntu-24')[0], '/v1/vm-images/{name}')

    def test_rejects_writes_traversal_and_wrong_product_before_http(self):
        for path in ('/v1/tenants/../settings', '/v1/tenants/%2e%2e', '/v1/tenants/a?token=x',
                     '/v1/tenants/a#frag', '/v1/settings/provisioning-profiles/validate', '/v1/events'):
            with self.subTest(path=path), patch.object(client, 'http_get') as http, self.assertRaises(client.ReadError):
                self.reader().read(path)
            http.assert_not_called()
        with self.assertRaises(client.ReadError):
            self.reader('compute-provisioning', 'vmaas').read('/v1/baremetal-instances')
        with self.assertRaises(client.ReadError):
            self.reader('vm-images').read('/v1/vm-images')

    def test_pinned_org_and_query_contract(self):
        with patch.object(client, 'http_get', return_value={'requests': []}) as http:
            result = self.reader('compute-api').read('/v1/requests')
        self.assertTrue(result['complete'])
        self.assertIn('/v1/requests?org_id=test-org', http.call_args.args[0])
        for query in ({'org_id': 'another'}, {'token': 'fixture'}, {'vpc_id': []}, [], {'vpc_id': 'x\n'}):
            with self.subTest(query=query), self.assertRaises(client.ReadError):
                self.reader('compute-api').read('/v1/requests', query)
        with self.assertRaises(client.ReadError):
            self.reader().read('/v1/tenants/another')

    def test_tenant_scope_rejects_unfiltered_deployment_routes(self):
        self.profile['scope'] = 'tenant'
        with self.assertRaises(client.ReadError):
            self.reader().read('/v1/tenants')
        with patch.object(client, 'http_get', return_value={'data': {'org_id': 'test-org'}}):
            self.assertTrue(self.reader().read('/v1/tenants/test-org')['complete'])
        with patch.object(client, 'http_get', return_value={'instances': []}):
            self.assertTrue(self.reader('compute-api').read('/v1/instances')['complete'])

    def test_collection_envelopes_and_invalid_responses(self):
        for service, path, body in [('tenant-mgmt', '/v1/tenants', {'data': []}),
                                    ('settings', '/v1/settings/instance-types', []),
                                    ('inventory', '/v1/machines', {'machines': []}),
                                    ('compute-provisioning', '/v1/virtual-instances', {'items': []})]:
            with self.subTest(service=service), patch.object(client, 'http_get', return_value=body):
                result = self.reader(service).read(path, all_pages=True)
                self.assertTrue(result['complete'])
                self.assertEqual(result['returned'], 0)
        with patch.object(client, 'http_get', return_value={'unexpected': []}):
            result = self.reader().read('/v1/tenants')
            self.assertFalse(result['complete'])
            self.assertIn('contract', result['error'])

    def test_first_page_failure_retains_empty_data_and_original_cause(self):
        with patch.object(client, 'http_get', side_effect=client.ReadError('HTTP 503')):
            result = self.reader().read('/v1/tenants', all_pages=True)
        self.assertFalse(result['complete'])
        self.assertEqual(result['data'], [])
        self.assertEqual(result['returned'], 0)
        self.assertEqual(result['pages'], 0)
        self.assertEqual(result['error'], 'HTTP 503')
        self.assertEqual(result['requests'][0]['error'], 'HTTP 503')

    def test_malformed_collection_members_are_incomplete_without_crashing_projections(self):
        for rows in ([None], ['tenant'], [3], [{'org_id': 'a'}, []]):
            with self.subTest(rows=rows), patch.object(client, 'http_get', return_value={'data': rows}):
                result = self.reader().read('/v1/tenants', all_pages=True)
            self.assertFalse(result['complete'])
            self.assertEqual(result['data'], [])
            self.assertIn('contract', result['error'])

    def test_pagination_complete_single_page_partial_and_failure(self):
        pages = [{'page': 1, 'limit': 1, 'total': 2, 'vm_metering': [{'id': 1}]},
                 {'page': 2, 'limit': 1, 'total': 2, 'vm_metering': [{'id': 2}]}]
        with patch.object(client, 'http_get', side_effect=pages) as http:
            result = self.reader('events').read('/v1/events/metering', {'limit': 1}, True)
        self.assertTrue(result['complete'])
        self.assertEqual(result['pages'], 2)
        self.assertIn('page=2', http.call_args.args[0])
        with patch.object(client, 'http_get', return_value=pages[0]):
            self.assertFalse(self.reader('events').read('/v1/events/metering', {'limit': 1})['complete'])
        with patch.object(client, 'http_get', side_effect=[pages[0], client.ReadError('HTTP 503')]):
            result = self.reader('events').read('/v1/events/metering', {'limit': 1}, True)
        self.assertFalse(result['complete'])
        self.assertEqual(result['data'], [{'id': 1}])
        self.assertEqual(result['error'], 'HTTP 503')

    def test_observed_null_metering_list_requires_zero_total(self):
        for total, complete in ((0, True), (1, False)):
            with self.subTest(total=total), patch.object(client, 'http_get', return_value={
                    'page': 1, 'limit': 100, 'total': total, 'vm_metering': None}):
                result = self.reader('events').read('/v1/events/metering', all_pages=True)
                self.assertEqual(result['complete'], complete)
                if complete:
                    self.assertEqual(result['data'], [])
                    self.assertIn('null', result['compatibility_notes'][0])

    def test_pagination_rejects_changes_duplicates_and_bounds(self):
        first = {'page': 1, 'limit': 1, 'total': 2, 'vm_metering': [{'id': 1}]}
        for second in ({'page': 2, 'limit': 1, 'total': 3, 'vm_metering': [{'id': 2}]},
                       {'page': 2, 'limit': 1, 'total': 2, 'vm_metering': [{'id': 1}]},
                       {'page': 2, 'limit': 1, 'total': 2, 'vm_metering': []}):
            with self.subTest(second=second), patch.object(client, 'http_get', side_effect=[first, second]):
                self.assertFalse(self.reader('events').read('/v1/events/metering', {'limit': 1}, True)['complete'])
        with patch.object(client, 'MAX_PAGES', 1), patch.object(client, 'http_get', return_value=first):
            self.assertIn('bound', self.reader('events').read('/v1/events/metering', {'limit': 1}, True)['error'])
        for query in ({'limit': 101}, {'page': True}, {'limit': 0}):
            with self.assertRaises(client.ReadError):
                self.reader('events').read('/v1/events/metering', query)

    def test_auth_is_service_specific_and_output_is_redacted(self):
        self.profile['auth'] = {'type': 'token_command', 'command': ['/service-credential-helper']}
        with patch.object(client, 'acquire_token', return_value='fixture-auth-value') as auth, patch.object(
                client, 'http_get', return_value={'data': {'password': 'fixture-private', 'echo': 'fixture-auth-value',
                                                          'user_data': 'fixture-cloud-init'}}) as http:
            result = self.reader().read('/v1/tenants/test-org')
        auth.assert_called_once_with(self.profile['auth'])
        self.assertEqual(http.call_args.args[1]['Authorization'], 'Bearer fixture-auth-value')
        for value in ('fixture-private', 'fixture-auth-value', 'fixture-cloud-init'):
            self.assertNotIn(value, json.dumps(result))

    def test_real_cli_transport_and_missing_service(self):
        requests = []
        class Handler(BaseHTTPRequestHandler):
            def do_GET(self):
                requests.append((self.path, self.headers.get('Authorization')))
                self.send_response(200)
                self.end_headers()
                self.wfile.write(b'{"items": []}')
            def log_message(self, *args):
                pass
        server = ThreadingHTTPServer(('127.0.0.1', 0), Handler)
        thread = threading.Thread(target=server.serve_forever, daemon=True)
        thread.start()
        try:
            with tempfile.TemporaryDirectory() as directory:
                profile = copy.deepcopy(self.profile)
                profile['base_url'] = 'http://127.0.0.1:' + str(server.server_port)
                registry = Path(directory) / 'connections.json'
                registry.write_text(json.dumps({'version': 1, 'default': 'lab', 'connections': {
                    'lab': {'services': {'compute-provisioning': profile}}}}))
                script = Path(client.__file__).with_name('vmaas_read.py')
                argv = [sys.executable, str(script), '--service', 'compute-provisioning', '--path', '/v1/virtual-instances', '--all']
                env = dict(os.environ, NICO_CONNECTIONS_FILE=str(registry))
                result = subprocess.run(argv, capture_output=True, text=True, env=env, timeout=10)
                self.assertEqual(result.returncode, 0, result.stderr)
                self.assertTrue(json.loads(result.stdout)['complete'])
                self.assertEqual(requests, [('/v1/virtual-instances', None)])
                argv[argv.index('compute-provisioning')] = 'vm-images'
                argv[argv.index('/v1/virtual-instances')] = '/v1/vm-images'
                missing = subprocess.run(argv, capture_output=True, text=True, env=env, timeout=10)
                self.assertEqual(missing.returncode, 1)
                self.assertIn('not configured', missing.stderr)
        finally:
            server.shutdown()
            server.server_close()
            thread.join()


if __name__ == '__main__':
    unittest.main()
