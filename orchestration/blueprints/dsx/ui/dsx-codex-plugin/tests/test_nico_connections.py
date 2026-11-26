# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Exercise local connection management without any NICo or credential access."""
import copy
import json
import os
from pathlib import Path
import stat
import subprocess
import sys
import tempfile
import unittest


SCRIPT = Path(__file__).resolve().parents[1] / 'scripts' / 'nico_connections.py'


class ConnectionManagerTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        self.registry = self.root / 'config' / 'connections.json'
        self.env = dict(os.environ, NICO_CONNECTIONS_FILE=str(self.registry))
        self.profile = {
            'rest': {'base_url': 'http://127.0.0.1:30388', 'org': 'test-org'},
            'auth': {'type': 'token_command', 'command': ['/never/execute/this/helper']},
            'sites': ['site-one'],
        }

    def run_cli(self, *args, success=True):
        result = subprocess.run(
            [sys.executable, str(SCRIPT), *args],
            env=self.env, capture_output=True, text=True, timeout=10,
        )
        if success:
            self.assertEqual(result.returncode, 0, result.stderr)
            return json.loads(result.stdout)
        self.assertNotEqual(result.returncode, 0)
        self.assertNotIn('Traceback', result.stderr)
        return result

    def write_profile(self, profile=None):
        path = self.root / 'profile.json'
        path.write_text(json.dumps(self.profile if profile is None else profile))
        return str(path)

    def add(self, name='local', profile=None):
        return self.run_cli('add', name, '--file', self.write_profile(profile))

    def registry_data(self):
        return json.loads(self.registry.read_text())

    def test_list_without_registry_is_empty_and_does_not_create_file(self):
        result = self.run_cli('list')
        self.assertEqual(result['connections'], [])
        self.assertEqual(result['registry'], str(self.registry))
        self.assertFalse(self.registry.exists())

    def test_extra_service_transport_is_rejected_without_changing_saved_state(self):
        self.add()
        original = self.registry.read_bytes()
        profile = dict(self.profile, transport={'url': 'https://unused.example.test'})
        self.run_cli('update', 'local', '--file', self.write_profile(profile), success=False)
        self.assertEqual(original, self.registry.read_bytes())

    def test_saved_rest_reads_ignore_unrelated_legacy_metadata(self):
        profile = dict(self.profile, retired_transport={'url': 'invalid-retired-url'})
        self.registry.parent.mkdir(parents=True)
        self.registry.write_text(json.dumps({'version': 1, 'default': 'local',
                                            'connections': {'local': profile}}))
        shown = self.run_cli('show', 'local')
        self.assertEqual(self.profile['rest'], shown['rest'])
        self.assertNotIn('retired_transport', shown)
        result = subprocess.run(
            [sys.executable, '-c', 'import nico_read; print(nico_read.load_connection()[0])'],
            env=dict(self.env, PYTHONPATH=str(SCRIPT.parent)), capture_output=True, text=True, timeout=5)
        self.assertEqual(0, result.returncode, result.stderr)
        self.assertEqual('local', result.stdout.strip())

    def test_add_list_show_and_select_default(self):
        self.add()
        self.assertEqual(self.registry_data()['connections']['local'], self.profile)
        shown = self.run_cli('show', 'local')
        self.assertEqual(shown['rest'], self.profile['rest'])
        self.assertEqual(shown['auth_type'], 'token_command')
        self.assertNotIn('auth', shown)
        self.assertFalse(shown['default'])
        self.assertEqual(self.run_cli('list')['connections'], [shown])
        self.run_cli('use', 'local')
        self.assertEqual(self.registry_data()['default'], 'local')
        self.assertTrue(self.run_cli('show', 'local')['default'])

    def test_update_and_remove_preserve_independent_connections(self):
        self.add()
        second = copy.deepcopy(self.profile)
        second['rest'] = {'base_url': 'https://nico.example.test', 'org': 'another-org'}
        self.add('other', second)
        self.run_cli('use', 'local')
        replacement = copy.deepcopy(self.profile)
        replacement['sites'] = ['site-two']
        self.run_cli('update', 'local', '--file', self.write_profile(replacement))
        data = self.registry_data()
        self.assertEqual(data['connections'], {'local': replacement, 'other': second})
        self.assertEqual(data['default'], 'local')
        self.run_cli('remove', 'other')
        self.assertEqual(self.registry_data()['connections'], {'local': replacement})
        self.assertEqual(self.registry_data()['default'], 'local')

    def test_presentation_survives_save_show_and_list_without_exposing_credentials(self):
        self.profile['presentation'] = {'mode': 'booth', 'ui_base_url': 'http://ui.example.test/nico-ui/',
            'site_hardware': {'11111111-1111-4111-8111-111111111111': 'simulated'}}
        self.add()
        visible = {key: value for key, value in self.profile['presentation'].items() if key != 'ui_base_url'}
        self.assertEqual(visible, self.run_cli('show', 'local')['presentation'])
        self.assertEqual(visible, self.run_cli('list')['connections'][0]['presentation'])
        self.assertEqual(self.profile['presentation'], self.registry_data()['connections']['local']['presentation'])
        self.assertNotIn('/never/', json.dumps(self.run_cli('show', 'local')))

    def test_presentation_rejects_secret_urls_unknown_fields_and_unidentified_sites(self):
        for settings in ({'ui_base_url': 'https://user:private@ui.example.test/'},
                         {'ui_base_url': 'https://ui.example.test/?token=private'},
                         {'ui_base_url': 'https://ui.example.test/#private'},
                         {'site_hardware': {'lab': 'physical'}}, {'mode': 'unattended'},
                         {'token': 'private'}):
            with self.subTest(settings=settings):
                self.profile['presentation'] = settings
                self.run_cli('add', 'local', '--file', self.write_profile(), success=False)
        self.assertFalse(self.registry.exists())

    def test_concurrent_adds_serialize_the_entire_read_modify_write(self):
        self.add()
        profile_file = self.write_profile()
        env = dict(self.env, PYTHONPATH=str(SCRIPT.parent))
        # Pause one real CLI after loading. A second writer must not finish until
        # the first transaction commits, then must load the newly committed data.
        first_code = '''
import sys
import nico_connections as connections
original_load = connections.load
def paused_load(path):
    result = original_load(path)
    print("loaded", flush=True)
    if sys.stdin.readline().strip() != "continue":
        raise RuntimeError("test writer was not released")
    return result
connections.load = paused_load
connections.main()
'''
        second_code = '''
import nico_connections as connections
print("started", flush=True)
connections.main()
'''
        writers = []
        try:
            first = subprocess.Popen([sys.executable, '-c', first_code, 'add', 'first', '--file', profile_file],
                                     env=env, stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)
            writers.append(first)
            self.assertEqual('loaded', first.stdout.readline().strip())
            second = subprocess.Popen([sys.executable, '-c', second_code, 'add', 'second', '--file', profile_file],
                                      env=env, stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)
            writers.append(second)
            self.assertEqual('started', second.stdout.readline().strip())
            with self.assertRaises(subprocess.TimeoutExpired):
                second.communicate(timeout=0.25)
            first_out, first_err = first.communicate('continue\n', timeout=5)
            second_out, second_err = second.communicate(timeout=5)
            self.assertEqual(0, first.returncode, first_err)
            self.assertEqual(0, second.returncode, second_err)
            self.assertEqual('first', json.loads(first_out)['connection'])
            self.assertEqual('second', json.loads(second_out)['connection'])
            self.assertEqual({'local', 'first', 'second'}, set(self.registry_data()['connections']))
        finally:
            for process in writers:
                if process.poll() is None:
                    process.kill()
                process.communicate()

    def test_removing_default_clears_it_without_selecting_another(self):
        self.add()
        self.add('other')
        self.run_cli('use', 'local')
        self.run_cli('remove', 'local')
        self.assertIsNone(self.registry_data()['default'])
        self.assertEqual(list(self.registry_data()['connections']), ['other'])

    def test_duplicate_add_does_not_overwrite(self):
        self.add()
        before = self.registry.read_bytes()
        replacement = copy.deepcopy(self.profile)
        replacement['sites'] = ['replacement-site']
        self.run_cli('add', 'local', '--file', self.write_profile(replacement), success=False)
        self.assertEqual(self.registry.read_bytes(), before)

    def test_unknown_connection_actions_do_not_change_registry(self):
        self.add()
        before = self.registry.read_bytes()
        for action in ('show', 'use', 'remove', 'update'):
            with self.subTest(action=action):
                args = ['--file', self.write_profile()] if action == 'update' else []
                self.run_cli(action, 'missing', *args, success=False)
                self.assertEqual(self.registry.read_bytes(), before)

    def test_registry_is_private_after_add_and_replacement(self):
        self.add()
        self.assertEqual(stat.S_IMODE(self.registry.stat().st_mode), 0o600)
        # An update replaces even an accidentally broadened file with a private one.
        self.registry.chmod(0o644)
        self.run_cli('use', 'local')
        self.assertEqual(stat.S_IMODE(self.registry.stat().st_mode), 0o600)

    def test_rejects_raw_secret_auth_without_echo_or_registry_mutation(self):
        self.add()
        before = self.registry.read_bytes()
        secret = 'never-print-this-secret'
        bad_auth = [
            {'type': 'bearer', 'token': secret},
            {'type': 'token_command', 'command': ['/helper'], 'token': secret},
            {'type': 'kubernetes_client_credentials', 'client_secret': secret},
        ]
        for auth in bad_auth:
            with self.subTest(auth_type=auth['type']):
                profile = copy.deepcopy(self.profile)
                profile['auth'] = auth
                result = self.run_cli('update', 'local', '--file', self.write_profile(profile), success=False)
                self.assertNotIn(secret, result.stdout + result.stderr)
                self.assertEqual(self.registry.read_bytes(), before)

    def test_rejects_unsafe_or_malformed_endpoint_urls(self):
        bad_urls = [
            'https://user:secret@nico.example.test',
            'https://@nico.example.test',
            'https://nico.example.test?token=secret',
            'https://nico.example.test#secret',
            'http://nico.example.test',
            'file:///tmp/nico',
            'https://nico.example.test:bad',
            'https://nico.example.test:70000',
            'https://nico.example.test:0',
            'https://nico.example.test\n',
            'https://nico.example.test/../api',
            'https://nico.example.test/%2e%2e/api',
            'https://nico.example.test/./api',
            'https://nico.example.test/\x7fapi',
        ]
        for url in bad_urls:
            with self.subTest(url=url):
                profile = copy.deepcopy(self.profile)
                profile['rest']['base_url'] = url
                result = self.run_cli('add', 'unsafe', '--file', self.write_profile(profile), success=False)
                self.assertNotIn('secret', result.stdout + result.stderr)
                self.assertFalse(self.registry.exists())

    def test_manager_and_reader_accept_the_same_valid_endpoint_forms(self):
        for url in ('http://127.0.0.2:30388', 'http://[::1]:30388', 'http://LOCALHOST:30388',
                    'https://nico.example.test/api/'):
            with self.subTest(url=url):
                profile = copy.deepcopy(self.profile)
                profile['rest']['base_url'] = url
                action = 'update' if self.registry.exists() else 'add'
                self.run_cli(action, 'local', '--file', self.write_profile(profile))
                command = 'import nico_read; print(nico_read.load_connection()[1]["rest"]["base_url"])'
                result = subprocess.run([sys.executable, '-c', command],
                                        env=dict(self.env, PYTHONPATH=str(SCRIPT.parent)),
                                        capture_output=True, text=True, timeout=5)
                self.assertEqual(0, result.returncode, result.stderr)
                self.assertEqual(url.rstrip('/'), result.stdout.strip())

    def test_kubernetes_auth_saves_only_credential_references(self):
        profile = copy.deepcopy(self.profile)
        profile['auth'] = {
            'type': 'kubernetes_client_credentials',
            'kubectl': '/never/execute/kubectl',
            'context': 'microk8s',
            'namespace': 'nico',
            'secret_name': 'service-account',
            'secret_key': 'client-secret',
            'token_url': 'http://127.0.0.1:30400/token',
            'client_id': 'nico-demo',
        }
        self.add(profile=profile)
        self.assertEqual(self.run_cli('show', 'local')['auth_type'], 'kubernetes_client_credentials')
        self.assertEqual(self.registry_data()['connections']['local']['auth'], profile['auth'])
        before = self.registry.read_bytes()
        profile['auth']['token_url'] = 'https://user:secret@idp.example.test/token'
        self.run_cli('update', 'local', '--file', self.write_profile(profile), success=False)
        self.assertEqual(self.registry.read_bytes(), before)

    def test_malformed_profile_shapes_fail_cleanly(self):
        for profile in ([], None, {'rest': []}, {'rest': self.profile['rest'], 'auth': []}):
            with self.subTest(profile=profile):
                # Write directly because None otherwise selects the standard fixture.
                path = self.root / 'malformed.json'
                path.write_text(json.dumps(profile))
                self.run_cli('add', 'invalid', '--file', str(path), success=False)
                self.assertFalse(self.registry.exists())


if __name__ == '__main__':
    unittest.main()
