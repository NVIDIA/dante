# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
import base64
import hashlib
import importlib.util
from pathlib import Path
import tempfile
import unittest


def module(name):
    spec = importlib.util.spec_from_file_location(name, Path(__file__).with_name(name + '.py'))
    result = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(result)
    return result


host = module('ssh_vm_console')
guest = module('verify_console_key')


class ConsoleTrustTests(unittest.TestCase):
    def test_reprovisioned_console_does_not_authorize_previous_guest_key(self):
        old = base64.b64encode(b'previous-guest').decode()
        new = base64.b64encode(b'current-guest').decode()
        console = 'ssh-ed25519 ' + old + ' old\nboot\nssh-ed25519 ' + new + ' new\n'
        expected = 'SHA256:' + base64.b64encode(hashlib.sha256(b'current-guest').digest()).decode().rstrip('=')
        self.assertEqual(host.latest_console_fingerprint(console), expected)
        with self.assertRaises(ValueError):
            host.latest_console_fingerprint('no guest host key\n')

    def test_recycled_ip_with_wrong_key_cannot_replace_trust(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / 'known_hosts'
            path.write_text('old trust\n')
            key = base64.b64encode(b'new-key').decode()
            with self.assertRaises(ValueError):
                guest.admit_key(path, '192.0.2.1', '192.0.2.1 ssh-ed25519 ' + key, ['unmatched'])
            self.assertEqual(path.read_text(), 'old trust\n')

    def test_console_matched_key_updates_only_its_address(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / 'known_hosts'
            path.write_text('192.0.2.1 old key\n192.0.2.2 preserved key\n')
            raw = b'console-verified-key'
            key = base64.b64encode(raw).decode()
            fp = 'SHA256:' + base64.b64encode(hashlib.sha256(raw).digest()).decode().rstrip('=')
            self.assertEqual(guest.admit_key(path, '192.0.2.1', '192.0.2.1 ssh-ed25519 ' + key, [fp]), fp)
            self.assertEqual(path.read_text(), '192.0.2.2 preserved key\n192.0.2.1 ssh-ed25519 ' + key + '\n')
            self.assertEqual(path.stat().st_mode & 0o777, 0o600)

    def test_address_alone_does_not_authorize_another_tenant_or_unready_instance(self):
        instance = {'siteId': 'site', 'tenantId': 'other', 'status': 'Ready',
                    'interfaces': [{'ipAddresses': ['192.0.2.1']}]}
        with self.assertRaises(ValueError):
            host.matching_instance([instance], '192.0.2.1', 'site', 'tenant')
        instance['tenantId'] = 'tenant'
        instance['status'] = 'Provisioning'
        with self.assertRaises(ValueError):
            host.matching_instance([instance], '192.0.2.1', 'site', 'tenant')
        instance['status'] = 'Ready'
        self.assertIs(host.matching_instance([instance], '192.0.2.1', 'site', 'tenant'), instance)
        with self.assertRaises(ValueError):
            host.matching_instance([instance, instance], '192.0.2.1', 'site', 'tenant')

    def test_console_must_be_from_the_owned_running_vm(self):
        vm = {'smbios_serial': 'serial', 'stack': 'foreign', 'state': 'running'}
        with self.assertRaises(ValueError):
            host.owned_vm([vm], 'serial', 'owned')
        vm['stack'] = 'owned'
        vm['state'] = 'stopped'
        with self.assertRaises(ValueError):
            host.owned_vm([vm], 'serial', 'owned')
        vm['state'] = 'running'
        self.assertIs(host.owned_vm([vm], 'serial', 'owned'), vm)


if __name__ == '__main__':
    unittest.main()
