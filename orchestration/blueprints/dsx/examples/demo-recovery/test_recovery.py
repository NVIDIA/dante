# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
import importlib.util
import io
import json
from pathlib import Path
import tempfile
import tarfile
import unittest
from unittest.mock import Mock, patch

spec = importlib.util.spec_from_file_location('recovery', Path(__file__).with_name('recovery.py'))
r = importlib.util.module_from_spec(spec)
spec.loader.exec_module(r)


class RecoverySafetyTests(unittest.TestCase):
    def test_snapshot_start_preserves_identity_and_skips_running_vms(self):
        profile = {'vm_client': '/demo/vm', 'stacks': ['demo'], 'stack_files': ['old.yaml'],
                   'daemon_service': 'demo.service', 'start_mode': 'snapshot',
                   'start_first': ['control-plane'], 'resume_commands': [['resume']]}
        machines = [{'id': 'host-id', 'name': 'host', 'stack': 'demo', 'state': 'stopped'},
                    {'id': 'cp-id', 'name': 'control-plane', 'stack': 'demo', 'state': 'stopped'},
                    {'id': 'running-id', 'name': 'bmc', 'stack': 'demo', 'state': 'running'}]
        with patch.object(r, 'vm_inventory', return_value=machines), patch.object(r, 'run') as execute:
            r.start_demo(profile)
        self.assertEqual([c.args[0] for c in execute.call_args_list], [
            ['systemctl', '--user', 'start', 'demo.service'],
            ['/demo/vm', 'start', 'cp-id'], ['/demo/vm', 'start', 'host-id'], ['resume']])

    def test_snapshot_start_rejects_missing_or_unowned_inventory(self):
        profile = {'vm_client': 'vm', 'stacks': ['demo'], 'stack_files': [],
                   'daemon_service': 'demo.service', 'start_mode': 'snapshot'}
        for machines in ([], [{'id': 'id', 'name': 'host', 'stack': 'other', 'state': 'stopped'}]):
            with self.subTest(machines=machines), patch.object(r, 'vm_inventory', return_value=machines), \
                    patch.object(r, 'run') as execute, self.assertRaises(ValueError):
                r.start_demo(profile)
            self.assertEqual(execute.call_count, 1)

    def test_capture_retries_graceful_stop_without_killing(self):
        profile = {'vm_client': 'vm', 'stacks': ['demo'], 'stack_files': ['demo.yaml'],
                   'daemon_service': 'demo.service', 'shutdown_retry_seconds': 15}
        running = {'id': 'id', 'stack': 'demo', 'state': 'running'}
        stopped = dict(running, state='stopped')
        error = r.subprocess.TimeoutExpired(['vm', 'stack'], 900)
        with patch.object(r, 'vm_inventory', side_effect=[[running], [stopped], [stopped], [stopped]]), \
                patch.object(r, 'run', side_effect=[error, None, None]) as execute, \
                patch.object(r.time, 'sleep') as sleep:
            r.stop_demo(profile)
        sleep.assert_called_once_with(15)
        self.assertEqual([c.args[0] for c in execute.call_args_list], [
            ['vm', 'stack', '-f', 'demo.yaml', 'stop'],
            ['vm', 'stack', '-f', 'demo.yaml', 'stop'],
            ['systemctl', '--user', 'stop', 'demo.service']])

    def test_shutdown_race_accepts_only_a_stopped_owned_vm(self):
        running = {'id': 'owned', 'name': 'host', 'stack': 'demo',
                   'state': 'running', 'runtime': {'phase': 'running'}}
        stopped = dict(running, state='stopped', runtime=None)
        profile = {'stacks': ['demo'], 'vm_client': 'vm',
                   'stack_files': ['demo.yaml'], 'daemon_service': 'owned.service'}
        for observed, expected_error in [
            ([stopped], None), ([], None), ([running], r.subprocess.CalledProcessError),
            ([dict(stopped, stack='foreign')], ValueError),
        ]:
            def command(args, **kwargs):
                if args[-1] == 'stop' or args[1:2] == ['kill']:
                    raise r.subprocess.CalledProcessError(1, args)
            with self.subTest(observed=observed), \
                 patch.object(r, 'vm_inventory', side_effect=[[running], [running], observed, [stopped]]), \
                 patch.object(r, 'run', side_effect=command) as execute:
                # The service stop succeeds; only the native stack/VM stop fails.
                def controlled(args, **kwargs):
                    if args[0] == 'vm':
                        return command(args, **kwargs)
                execute.side_effect = controlled
                if expected_error:
                    with self.assertRaises(expected_error):
                        r.stop_demo(profile, replacement=True)
                    self.assertNotIn(['systemctl', '--user', 'stop', 'owned.service'],
                                     [call.args[0] for call in execute.call_args_list])
                else:
                    r.stop_demo(profile, replacement=True)
                    self.assertEqual(execute.call_args_list[-1].args[0],
                                     ['systemctl', '--user', 'stop', 'owned.service'])

    def test_capture_can_opt_into_native_force_stop_after_successful_quiesce(self):
        running = {'id': 'owned', 'name': 'host', 'stack': 'demo',
                   'state': 'running', 'runtime': {'phase': 'running'}}
        stopped = dict(running, state='stopped', runtime=None)
        profile = {'vm_client': 'vm', 'stacks': ['demo'], 'stack_files': ['demo.yaml'],
                   'daemon_service': 'demo.service', 'quiesce_commands': [['quiesce']],
                   'force_stop_after_quiesce': True}
        def command(args, **kwargs):
            if args == ['vm', 'stack', '-f', 'demo.yaml', 'stop']:
                raise r.subprocess.CalledProcessError(1, args)
        with patch.object(r, 'vm_inventory', side_effect=[[running], [running], [stopped]]), \
             patch.object(r, 'run', side_effect=command) as execute:
            r.stop_demo(profile)
        calls = [call.args[0] for call in execute.call_args_list]
        self.assertLess(calls.index(['quiesce']), calls.index(['vm', 'kill', 'owned']))
        self.assertEqual(calls[-1], ['systemctl', '--user', 'stop', 'demo.service'])
        with patch.object(r, 'vm_inventory', return_value=[running]), \
             patch.object(r, 'run', side_effect=r.subprocess.CalledProcessError(1, ['quiesce'])) as execute, \
             self.assertRaises(r.subprocess.CalledProcessError):
            r.stop_demo(profile)
        self.assertEqual([call.args[0] for call in execute.call_args_list], [['quiesce']])

    def test_profile_can_allow_time_for_application_shutdown_during_replacement(self):
        stopped = {'id': 'owned', 'stack': 'demo', 'state': 'stopped'}
        profile = {'vm_client': 'vm', 'stacks': ['demo'], 'stack_files': ['demo.yaml'],
                   'daemon_service': 'demo.service', 'quiesce_commands': [['quiesce']],
                   'quiesce_timeout_seconds': 600}
        with patch.object(r, 'vm_inventory', return_value=[stopped]), patch.object(r, 'run') as execute:
            r.stop_demo(profile, replacement=True)
        self.assertEqual(execute.call_args_list[0].kwargs['timeout'], 600)

    def test_invalid_shutdown_options_are_rejected_before_stopping_anything(self):
        for profile in [{'force_stop_after_quiesce': True},
                        {'force_stop_after_quiesce': 'false'},
                        {'force_stop_after_quiesce': 1},
                        {'quiesce_timeout_seconds': True},
                        {'quiesce_timeout_seconds': 0},
                        {'quiesce_timeout_seconds': 1801}]:
            with self.subTest(profile=profile), patch.object(r, 'run') as execute, \
                 patch.object(r, 'vm_inventory') as inventory, self.assertRaises(ValueError):
                r.stop_demo(profile)
            execute.assert_not_called()
            inventory.assert_not_called()

    def test_partial_shutdown_failure_restarts_prior_demo_without_replacing_files(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory) / 'demo'
            root.mkdir()
            (root / 'restore-result.json').write_text('{"result":"READY"}')
            profile = {'root': str(root), 'payload_paths': ['state']}
            manifest = {'host_contract': {}, 'logical_bytes': 1,
                        'sha256': {'demo.tar.zst': '0' * 64}}
            with patch.object(r, 'validate_bundle', return_value=(manifest, profile)), \
                 patch.object(r, 'owned_root', return_value=root), \
                 patch.object(r, 'host_contract', return_value={}), \
                 patch.object(r, 'boot_id', return_value='same-boot'), \
                 patch.object(r, 'unpack'), patch.object(r, 'scan_payload'), \
                 patch.object(r, 'run'), \
                 patch.object(r, 'vm_inventory', return_value=[{'id': 'prior'}]), \
                 patch.object(r, 'stop_demo', side_effect=RuntimeError('shutdown failed')), \
                 patch.object(r, 'start_demo') as restart, \
                 patch.object(r, 'exchange_payload') as exchange, \
                 self.assertRaises(RuntimeError):
                r.restore(Path(directory) / 'bundle', True)
            restart.assert_called_once_with(profile)
            exchange.assert_not_called()
            self.assertEqual(r.read_json(root / 'restore-result.json')['result'], 'FAILED')

    def test_failed_restore_does_not_recreate_a_previously_empty_stack(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory) / 'demo'
            root.mkdir()
            profile = {'root': str(root), 'payload_paths': ['state'],
                       'daemon_service': 'vm.service', 'sidecar_services': ['ui.service']}
            manifest = {'host_contract': {}, 'logical_bytes': 1,
                        'sha256': {'demo.tar.zst': '0' * 64}}
            with patch.object(r, 'validate_bundle', return_value=(manifest, profile)), \
                 patch.object(r, 'owned_root', return_value=root), \
                 patch.object(r, 'host_contract', return_value={}), \
                 patch.object(r, 'boot_id', return_value='same-boot'), \
                 patch.object(r, 'unpack'), patch.object(r, 'scan_payload'), \
                 patch.object(r, 'vm_inventory', return_value=[]), \
                 patch.object(r, 'run') as execute, patch.object(r, 'stop_demo'), \
                 patch.object(r, 'start_demo') as start, \
                 patch.object(r, 'verify_commands', side_effect=RuntimeError('not ready')), \
                 patch.object(r, 'exchange_payload') as exchange, \
                 self.assertRaises(RuntimeError):
                r.restore(Path(directory) / 'bundle', True)
            start.assert_called_once_with(profile)
            self.assertEqual(exchange.call_count, 2)
            self.assertEqual([c.args[0] for c in execute.call_args_list][-2:],
                             [['systemctl', '--user', 'start', 'vm.service'],
                              ['systemctl', '--user', 'start', 'ui.service']])
            result = r.read_json(root / 'restore-result.json')
            self.assertEqual(result['result'], 'FAILED')
            self.assertFalse(result['previous_demo_ready'])

    def test_restore_can_replace_an_empty_vm_catalog(self):
        profile = {'vm_client': '/demo/vm', 'stacks': ['demo'], 'stack_files': ['/demo/stack.yaml'],
                   'daemon_service': 'demo.service', 'quiesce_commands': [['guest-shutdown']]}
        with patch.object(r, 'vm_inventory', return_value=[]), patch.object(r, 'run') as execute:
            r.stop_demo(profile, replacement=True)
            self.assertEqual([c.args[0] for c in execute.call_args_list],
                             [['systemctl', '--user', 'stop', 'demo.service']])

    def test_capture_refuses_failed_application_quiesce_but_restore_can_continue(self):
        profile = {'vm_client': '/demo/vm', 'stacks': ['demo'], 'stack_files': ['/demo/stack.yaml'],
                   'daemon_service': 'demo.service', 'quiesce_commands': [['guest-shutdown']]}
        vm = {'id': 'owned', 'stack': 'demo', 'state': 'stopped'}
        def command(args, **kwargs):
            if args == ['guest-shutdown']:
                raise r.subprocess.CalledProcessError(1, args)
        with patch.object(r, 'vm_inventory', return_value=[vm]), patch.object(r, 'run', side_effect=command), self.assertRaises(r.subprocess.CalledProcessError):
            r.stop_demo(profile)
        with patch.object(r, 'vm_inventory', return_value=[vm]), patch.object(r, 'run', side_effect=command) as execute:
            r.stop_demo(profile, replacement=True)
            self.assertEqual(execute.call_args_list[-1].args[0], ['systemctl', '--user', 'stop', 'demo.service'])

    def test_console_stops_before_vms_and_starts_after_them(self):
        profile = {'vm_client': '/demo/vm', 'stacks': ['demo'], 'stack_files': ['/demo/stack.yaml'],
                   'daemon_service': 'demo.service', 'sidecar_services': ['console.service']}
        with patch.object(r, 'vm_inventory', return_value=[]), patch.object(r, 'run') as execute:
            r.stop_demo(profile)
            self.assertEqual(execute.call_args_list[0].args[0], ['systemctl', '--user', 'stop', 'console.service'])
            self.assertEqual(execute.call_args_list[-1].args[0], ['systemctl', '--user', 'stop', 'demo.service'])
            execute.reset_mock()
            r.start_demo(profile)
            self.assertEqual(execute.call_args_list[0].args[0], ['systemctl', '--user', 'start', 'demo.service'])
            self.assertEqual(execute.call_args_list[-1].args[0], ['systemctl', '--user', 'start', 'console.service'])

    def test_stack_start_helper_precedes_resume_and_console(self):
        profile = {'vm_client': '/demo/vm', 'stack_files': ['/demo/stack.yaml'],
                   'daemon_service': 'demo.service', 'sidecar_services': ['console.service'],
                   'stack_start_command': ['python3', '/demo/kit/start-stack.py'],
                   'resume_commands': [['resume-applications']]}
        with patch.object(r, 'run') as execute:
            r.start_demo(profile)
        self.assertEqual([c.args[0] for c in execute.call_args_list], [
            ['systemctl', '--user', 'start', 'demo.service'],
            ['python3', '/demo/kit/start-stack.py', '/demo/vm', '/demo/stack.yaml'],
            ['resume-applications'],
            ['systemctl', '--user', 'start', 'console.service'],
        ])

    def test_failed_stack_start_helper_does_not_resume_applications(self):
        profile = {'vm_client': '/demo/vm', 'stack_files': ['/demo/stack.yaml'],
                   'daemon_service': 'demo.service', 'sidecar_services': ['console.service'],
                   'stack_start_command': ['start-stack'],
                   'resume_commands': [['resume-applications']]}
        error = r.subprocess.CalledProcessError(1, ['start-stack'])
        with patch.object(r, 'run', side_effect=[None, error]) as execute, \
                self.assertRaises(r.subprocess.CalledProcessError):
            r.start_demo(profile)
        self.assertEqual(execute.call_count, 2)

    def test_stack_start_helper_rejects_malformed_commands(self):
        for command in ['start-stack', [], [''], [None]]:
            profile = {'vm_client': '/demo/vm', 'stack_files': ['/demo/stack.yaml'],
                       'daemon_service': 'demo.service', 'stack_start_command': command}
            with self.subTest(command=command), patch.object(r, 'run') as execute, \
                    self.assertRaises(ValueError):
                r.start_demo(profile)
            self.assertEqual(execute.call_count, 1)

    def test_path_escape_rejected(self):
        for name in ['/etc/passwd', '../state', 'state/../../outside', '.', '']:
            with self.subTest(name=name), self.assertRaises(ValueError):
                r.relative_path(name)

    def test_checksum_failure_does_not_run_teardown(self):
        with tempfile.TemporaryDirectory() as directory:
            p = Path(directory)
            for name in ['demo.tar.zst', 'recovery.py', 'profile.json']:
                (p / name).write_bytes(b'corrupted')
            (p / 'manifest.json').write_text(json.dumps({'schema': r.SCHEMA,
                'sha256': {name: '0' * 64 for name in ['demo.tar.zst', 'recovery.py', 'profile.json']}}))
            with patch.object(r, 'stop_demo') as stop, self.assertRaises(ValueError):
                r.restore(p, True)
            stop.assert_not_called()

    def test_corrupt_optional_update_is_rejected_before_teardown(self):
        with tempfile.TemporaryDirectory() as directory:
            bundle = Path(directory)
            for name in ['demo.tar.zst', 'recovery.py', 'updates.tar.zst']:
                (bundle / name).write_bytes(b'original')
            (bundle / 'profile.json').write_text('{"root":"/home/demo/recovery"}')
            manifest = {'schema': r.SCHEMA, 'root': '/home/demo/recovery', 'sha256': {
                name: r.digest(bundle / name) for name in
                ['demo.tar.zst', 'recovery.py', 'profile.json', 'updates.tar.zst']}}
            (bundle / 'manifest.json').write_text(json.dumps(manifest))
            self.assertEqual(r.validate_bundle(bundle)[0], manifest)
            (bundle / 'updates.tar.zst').write_bytes(b'changed')
            with patch.object(r, 'stop_demo') as stop, self.assertRaisesRegex(ValueError, 'updates.tar.zst'):
                r.restore(bundle, True)
            stop.assert_not_called()

    def test_unlisted_bundle_file_inventory_is_rejected(self):
        required = {name: 'a' * 64 for name in ['demo.tar.zst', 'recovery.py', 'profile.json']}
        for checksums in [dict(required, extra='b' * 64), {'updates.tar.zst': 'b' * 64}]:
            with self.subTest(checksums=checksums), self.assertRaises(ValueError):
                r.validate_manifest({'schema': r.SCHEMA, 'sha256': checksums})

    def test_update_archive_replaces_only_declared_regular_payload_files(self):
        for member_name, succeeds in [('kit/check.py', True), ('outside/check.py', False), ('../escape', False)]:
            with self.subTest(member=member_name), tempfile.TemporaryDirectory() as directory:
                stage = Path(directory)
                (stage / 'kit').mkdir()
                (stage / 'kit/check.py').write_text('old')
                stream = io.BytesIO()
                with tarfile.open(fileobj=stream, mode='w') as archive:
                    member = tarfile.TarInfo(member_name)
                    member.size = 3
                    archive.addfile(member, io.BytesIO(b'new'))
                stream.seek(0)
                process = Mock(stdout=stream)
                process.wait.return_value = process.poll.return_value = 0
                with patch.object(r.subprocess, 'Popen', return_value=process) as popen:
                    if succeeds:
                        r.unpack(Path('/bundle'), stage, [r.relative_path('kit')], 'updates.tar.zst')
                        self.assertEqual((stage / 'kit/check.py').read_text(), 'new')
                    else:
                        with self.assertRaises(ValueError):
                            r.unpack(Path('/bundle'), stage, [r.relative_path('kit')], 'updates.tar.zst')
                        self.assertEqual((stage / 'kit/check.py').read_text(), 'old')
                self.assertEqual(popen.call_args.args[0][-1], '/bundle/updates.tar.zst')

    def test_bundle_identity_includes_profile_driver_and_update(self):
        manifest = {'sha256': {name: 'a' * 64 for name in ['demo.tar.zst', 'recovery.py', 'profile.json']}}
        original = r.bundle_fingerprint(manifest)
        for name in ['recovery.py', 'profile.json', 'updates.tar.zst']:
            changed = {'sha256': dict(manifest['sha256'], **{name: 'b' * 64})}
            self.assertNotEqual(r.bundle_fingerprint(changed), original)
        self.assertEqual(r.bundle_fingerprint({'sha256': dict(reversed(list(manifest['sha256'].items())))}), original)

    def test_ssh_upload_works_with_macos_rsync_and_a_local_path_with_spaces(self):
        manifest = {'root': '/home/demo/demo-recovery', 'sha256': {'demo.tar.zst': 'a' * 64}}
        def remote(args, **kwargs):
            output = ''
            if args[-1] == 'pwd': output = '/home/demo\n'
            elif args[-1] == 'date +%s': output = '100\n'
            elif args[-1].startswith('cat '): output = json.dumps({'result': 'READY', 'bundle_sha256': 'a' * 64, 'bundle_fingerprint': r.bundle_fingerprint(manifest), 'restored_at': '2026-01-01T00:00:00+00:00'})
            return r.subprocess.CompletedProcess(args, 0, stdout=output)
        with patch.object(r, 'validate_bundle', return_value=(manifest, {})), \
             patch.object(r, 'run', side_effect=remote) as execute:
            r.remote_restore('/Volumes/Demo Drive/golden', 'demo-host', True)
        uploads = [c.args[0] for c in execute.call_args_list if c.args[0][0] == 'rsync']
        self.assertEqual(len(uploads), 1)
        self.assertNotIn('--protect-args', uploads[0])
        self.assertIn('--partial', uploads[0])
        self.assertEqual(uploads[0][-2], '/Volumes/Demo Drive/golden/')
        self.assertEqual(uploads[0][-1], 'demo-host:.cache/dante-demo-kits/' + r.bundle_fingerprint(manifest)[:20] + '/')

    def test_remote_job_success_requires_fresh_matching_ready_record(self):
        manifest = {'root': '/home/demo/demo-recovery', 'sha256': {'demo.tar.zst': 'a' * 64}}
        for record in [
            {'result': 'FAILED'},
            {'result': 'READY', 'bundle_sha256': 'b' * 64},
            {'result': 'READY', 'bundle_sha256': 'a' * 64, 'bundle_fingerprint': r.bundle_fingerprint(manifest),
             'restored_at': '1970-01-01T00:00:00+00:00'},
            {'result': 'READY', 'bundle_sha256': 'a' * 64, 'restored_at': '2026-01-01T00:00:00+00:00'},
            {'result': 'READY', 'bundle_sha256': 'a' * 64, 'bundle_fingerprint': 'b' * 64,
             'restored_at': '2026-01-01T00:00:00+00:00'},
        ]:
            def remote(args, **kwargs):
                output = ''
                if args[-1] == 'pwd': output = '/home/demo\n'
                elif args[-1] == 'date +%s': output = '100\n'
                elif args[-1].startswith('cat '): output = json.dumps(record)
                return r.subprocess.CompletedProcess(args, 0, stdout=output)
            with self.subTest(record=record), \
                 patch.object(r, 'validate_bundle', return_value=(manifest, {})), \
                 patch.object(r, 'run', side_effect=remote), self.assertRaises(RuntimeError):
                r.remote_restore('/bundle', 'demo-host', True)

    def test_missing_replacement_flag_blocks_ssh(self):
        with patch.object(r, 'run') as execute, self.assertRaises(ValueError):
            r.remote_restore('/does-not-matter', 'demo-host', False)
        execute.assert_not_called()

    def test_ssh_option_and_shell_injection_rejected(self):
        for host in ['-oProxyCommand=bad', 'host;reboot', 'host $(reboot)', 'host\nreboot']:
            with self.subTest(host=host), patch.object(r, 'run') as execute, self.assertRaises(ValueError):
                r.remote_restore('/does-not-matter', host, True)
            execute.assert_not_called()

    def test_missing_application_checks_cannot_report_ready(self):
        with self.assertRaises(ValueError):
            r.verify_commands({})

    def test_overlapping_payload_and_control_files_rejected(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory).resolve() / 'demo'
            root.mkdir()
            (root / 'owner.json').write_text(json.dumps({'owner': r.OWNER}))
            profile = {'root': str(root), 'vm_client': str(root / 'vm'),
                       'daemon_service': 'demo.service'}
            for paths in [['state', 'state/images'], ['state', 'state'], ['owner.json'], []]:
                with self.subTest(paths=paths), self.assertRaises(ValueError):
                    r.owned_root(dict(profile, payload_paths=paths))

    def test_partial_replacement_failure_restores_original_files(self):
        with tempfile.TemporaryDirectory() as directory:
            root, stage, backup = [Path(directory) / x for x in ['root', 'stage', 'backup']]
            for d in [root, stage, backup]:
                d.mkdir()
            for name in ['one', 'two']:
                (root / name).write_text('original-' + name)
                (stage / name).write_text('replacement-' + name)
            original_rename = Path.rename
            def fail_second(source, destination):
                if source == stage / 'two':
                    raise OSError('injected second file installation failure')
                return original_rename(source, destination)
            with patch.object(Path, 'rename', fail_second), self.assertRaises(OSError):
                r.exchange_payload(root, stage, backup, ['one', 'two'])
            for name in ['one', 'two']:
                self.assertEqual((root / name).read_text(), 'original-' + name)
                self.assertEqual((stage / name).read_text(), 'replacement-' + name)
            self.assertEqual(list(backup.iterdir()), [])


if __name__ == '__main__':
    unittest.main()
