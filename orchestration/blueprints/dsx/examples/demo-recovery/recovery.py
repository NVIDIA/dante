#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Capture and restore one explicitly owned, stopped demo VM installation.

Validate the complete target demo through replacement before relying on a bundle.
Bundles contain executable operator configuration and must come from a trusted
capture. SHA256 checks detect corruption; they are not publisher signatures.
"""
from __future__ import annotations

import argparse
import contextlib
import datetime
import fcntl
import hashlib
import io
import json
import os
from pathlib import Path, PurePosixPath
import platform
import re
import shlex
import shutil
import sqlite3
import subprocess
import sys
import tarfile
import tempfile
import time

OWNER = 'dante-demo-recovery'
SCHEMA = 'dante-demo-kit/v1'
DEDUP_SCHEMA = 'dante-demo-kit/restic-v1'


def run(args, *, capture=False, timeout=600):
    print('+ ' + shlex.join(map(str, args)), flush=True)
    return subprocess.run(list(map(str, args)), check=True, text=True,
                          capture_output=capture, timeout=timeout)


def read_json(path):
    return json.loads(Path(path).read_text())


def write_json(path, value):
    path = Path(path)
    tmp = path.with_name(path.name + '.partial')
    tmp.write_text(json.dumps(value, indent=2) + '\n')
    tmp.replace(path)


def digest(path):
    with Path(path).open('rb') as f:
        h = hashlib.sha256()
        for chunk in iter(lambda: f.read(8 << 20), b''):
            h.update(chunk)
    return h.hexdigest()


def bundle_fingerprint(manifest):
    """Identify the archive, driver, profile and optional update together."""
    identity = manifest['sha256']
    if manifest.get('schema') == DEDUP_SCHEMA:
        identity = {'files': identity, 'stream': manifest['stream']}
    checksums = json.dumps(identity, sort_keys=True, separators=(',', ':'))
    return hashlib.sha256(checksums.encode()).hexdigest()


def payload_digest(manifest):
    if manifest.get('schema') == DEDUP_SCHEMA:
        return manifest['stream']['sha256']
    return manifest['sha256']['demo.tar.zst']


def validate_manifest(manifest):
    if manifest.get('schema') == DEDUP_SCHEMA:
        files = manifest.get('sha256', {})
        required = {'recovery.py', 'profile.json', 'restic', 'repo-key', 'repository/config'}
        if not required.issubset(files):
            raise ValueError('Incomplete deduplicated bundle')
        for name, value in files.items():
            path = relative_path(name)
            if name not in required and name != 'updates.tar.zst' and path.parts[0] != 'repository':
                raise ValueError('Unexpected deduplicated bundle member')
            if not re.fullmatch('[0-9a-f]{64}', value):
                raise ValueError('Invalid checksum')
        stream = manifest.get('stream', {})
        if (stream.get('path') != 'demo.stream'
                or not re.fullmatch('[0-9a-f]{64}', stream.get('snapshot', ''))
                or not re.fullmatch('[0-9a-f]{64}', stream.get('sha256', ''))
                or not isinstance(stream.get('bytes'), int) or stream['bytes'] <= 0):
            raise ValueError('Invalid deduplicated stream description')
        return
    if manifest.get('schema') != SCHEMA:
        raise ValueError('Unsupported bundle schema')
    required = {'demo.tar.zst', 'recovery.py', 'profile.json'}
    if set(manifest['sha256']) not in (required, required | {'updates.tar.zst'}):
        raise ValueError('Incomplete or unsupported bundle inventory')
    if any(not re.fullmatch('[0-9a-f]{64}', value) for value in manifest['sha256'].values()):
        raise ValueError('Invalid checksum')


def relative_path(value):
    p = PurePosixPath(value)
    if not value or p.is_absolute() or '..' in p.parts or p == PurePosixPath('.'):
        raise ValueError(f'Unsafe payload path: {value!r}')
    return p


def owned_root(profile):
    root = Path(profile['root'])
    if not root.is_absolute() or root.resolve() != root or len(root.parts) < 4:
        raise ValueError('Expected an absolute, non-symlink demo installation directory')
    if read_json(root / 'owner.json').get('owner') != OWNER:
        raise ValueError('Destination has no matching demo ownership marker')
    if root.stat().st_uid != os.getuid():
        raise ValueError('Run as the user who owns this demo installation')
    paths = [relative_path(path) for path in profile['payload_paths']]
    if not paths or len(set(paths)) != len(paths):
        raise ValueError('Payload paths must be nonempty and unique')
    for path in paths:
        if any(other != path and other in path.parents for other in paths):
            raise ValueError('Payload paths must not overlap')
        if path.parts[0] in {'owner.json', 'recovery.lock', 'replaced', 'restore-result.json'}:
            raise ValueError('Recovery control files cannot be replaced by a payload')
    services = [profile['daemon_service'], *profile.get('sidecar_services', [])]
    if len(services) != len(set(services)) or any(
            not re.fullmatch(r'[A-Za-z0-9_][A-Za-z0-9_.-]*\.service', name)
            for name in services):
        raise ValueError('Invalid or duplicate demo service name')
    vm = Path(profile['vm_client'])
    if not vm.is_relative_to(root) or vm.resolve() != vm:
        raise ValueError('VM client must be inside the owned demo root')
    return root


def host_contract():
    os_release = platform.freedesktop_os_release()
    return {'architecture': platform.machine(), 'os': os_release.get('ID'),
            'os_version': os_release.get('VERSION_ID'), 'uid': os.getuid()}


def boot_id():
    return Path('/proc/sys/kernel/random/boot_id').read_text().strip()


@contextlib.contextmanager
def exclusive(root):
    with (root / 'recovery.lock').open('a') as f:
        fcntl.flock(f, fcntl.LOCK_EX | fcntl.LOCK_NB)
        yield


def verify_commands(profile):
    checks = profile.get('verify_commands', [])
    if not checks:
        raise ValueError('No application acceptance checks configured; cannot declare READY')
    for check in checks:
        if not check or not all(isinstance(x, str) for x in check):
            raise ValueError('Acceptance checks must be argument arrays')
        run(check, timeout=3600)


def vm_inventory(profile):
    return json.loads(run([profile['vm_client'], 'ps', '--format', 'json'],
                          capture=True).stdout)['machines']


def stop_demo(profile, replacement=False):
    retry_delay = profile.get('shutdown_retry_seconds', 0)
    if type(retry_delay) is not int or not 0 <= retry_delay <= 120:
        raise ValueError('shutdown_retry_seconds must be an integer from 0 through 120')
    force_after_quiesce = profile.get('force_stop_after_quiesce', False)
    if type(force_after_quiesce) is not bool:
        raise ValueError('force_stop_after_quiesce must be a boolean')
    if force_after_quiesce and not profile.get('quiesce_commands'):
        raise ValueError('force_stop_after_quiesce requires application shutdown commands')
    quiesce_timeout = profile.get('quiesce_timeout_seconds', 60 if replacement else 600)
    if type(quiesce_timeout) is not int or not 1 <= quiesce_timeout <= 1800:
        raise ValueError('quiesce_timeout_seconds must be an integer from 1 through 1800')
    allowed = set(profile['stacks'])
    inventory = vm_inventory(profile)
    for vm in inventory:
        if vm.get('stack') not in allowed:
            raise ValueError(f'Unexpected VM ownership: {vm.get("name")}')
    for service in reversed(profile.get('sidecar_services', [])):
        run(['systemctl', '--user', 'stop', service])
    if inventory:
        for command in profile.get('quiesce_commands', []):
            try:
                run(command, timeout=quiesce_timeout)
            except subprocess.SubprocessError:
                if not replacement:
                    raise
                print('Application shutdown unavailable; stopping the owned VM runtime for replacement.', flush=True)
        try:
            for manifest in reversed(profile['stack_files']):
                run([profile['vm_client'], 'stack', '-f', manifest, 'stop'], timeout=900)
        except subprocess.SubprocessError:
            if not (replacement or force_after_quiesce) and retry_delay:
                # A guest can complete clean shutdown just after the client's
                # deadline. Retry before the capture's finally block restarts it.
                time.sleep(retry_delay)
                for manifest in reversed(profile['stack_files']):
                    run([profile['vm_client'], 'stack', '-f', manifest, 'stop'], timeout=900)
                if any(v.get('stack') not in allowed or v.get('state') != 'stopped'
                       or v.get('runtime') for v in vm_inventory(profile)):
                    raise ValueError('Owned VMs did not finish the retried shutdown')
            elif not (replacement or force_after_quiesce):
                raise
            print('Completing owned shutdown through the native VM client.', flush=True)
            for vm in vm_inventory(profile):
                if vm.get('stack') not in allowed:
                    raise ValueError('Unexpected VM appeared during replacement shutdown')
                if vm.get('state') != 'stopped' or vm.get('runtime'):
                    try:
                        run([profile['vm_client'], 'kill', vm['id']], timeout=120)
                    except subprocess.SubprocessError:
                        # A guest can finish its requested shutdown between the
                        # inventory read and kill. Accept only observed absence
                        # or a fully stopped runtime; retain all ownership checks.
                        refreshed = vm_inventory(profile)
                        if any(v.get('stack') not in allowed for v in refreshed):
                            raise ValueError('Unexpected VM appeared during replacement shutdown')
                        current = [v for v in refreshed if v['id'] == vm['id']]
                        if any(v.get('state') != 'stopped' or v.get('runtime') for v in current):
                            raise
                        print('Owned VM finished shutdown before the kill request.', flush=True)
    for vm in vm_inventory(profile):
        if vm.get('state') != 'stopped' or vm.get('runtime'):
            raise ValueError(f'VM did not stop completely: {vm.get("name")}')
    run(['systemctl', '--user', 'stop', profile['daemon_service']])


def assert_quiescent(root):
    # Inspect the closed database, without changing VM metadata or SQL schemas.
    with sqlite3.connect((root / 'state/state.db').as_uri() + '?mode=ro', uri=True) as db:
        if db.execute('PRAGMA integrity_check').fetchone()[0] != 'ok':
            raise ValueError('VM metadata failed SQLite integrity check')
        tables = [x[0] for x in db.execute("SELECT name FROM sqlite_master WHERE type='table'")]
        for table in tables:
            if not re.fullmatch(r'[A-Za-z0-9_]+', table):
                raise ValueError('Unexpected VM database table name')
            columns = [x[1] for x in db.execute(f'PRAGMA table_info("{table}")')]
            if 'namespace_pid' in columns and db.execute(
                    f'SELECT count(*) FROM "{table}" WHERE namespace_pid > 0').fetchone()[0]:
                raise ValueError(f'Active network namespace remains in {table}')
        if 'machine_runtimes' in tables and db.execute(
                'SELECT count(*) FROM machine_runtimes').fetchone()[0]:
            raise ValueError('VM runtime metadata remains after shutdown')


def start_demo(profile):
    mode = profile.get('start_mode', 'stack')
    if mode not in ('stack', 'snapshot'):
        raise ValueError('start_mode must be stack or snapshot')
    first = profile.get('start_first', [])
    if not isinstance(first, list) or not all(isinstance(name, str) and name for name in first):
        raise ValueError('start_first must be a list of VM names')
    if mode == 'snapshot' and profile.get('stack_start_command') is not None:
        raise ValueError('snapshot startup cannot also run a stack_start_command')
    run(['systemctl', '--user', 'start', profile['daemon_service']])
    if mode == 'snapshot':
        inventory = vm_inventory(profile)
        allowed = set(profile['stacks'])
        if not inventory or any(v.get('stack') not in allowed for v in inventory):
            raise ValueError('Snapshot startup requires a nonempty, owned VM inventory')
        if not set(first).issubset({v['name'] for v in inventory}):
            raise ValueError('start_first names a VM absent from the captured inventory')
        order = {name: i for i, name in enumerate(first)}
        for machine in sorted(inventory, key=lambda v: (order.get(v['name'], len(order)), v['name'])):
            if machine.get('state') != 'running':
                run([profile['vm_client'], 'start', machine['id']], timeout=600)
    for manifest in profile['stack_files'] if mode == 'stack' else []:
        helper = profile.get('stack_start_command')
        if helper is not None:
            if not isinstance(helper, list) or not helper or not all(isinstance(x, str) and x for x in helper):
                raise ValueError('stack_start_command must be a nonempty command list')
            run([*helper, profile['vm_client'], manifest], timeout=3000)
        else:
            run([profile['vm_client'], 'stack', '-f', manifest, 'up'], timeout=3000)
    for command in profile.get('resume_commands', []):
        run(command, timeout=1800)
    for service in profile.get('sidecar_services', []):
        run(['systemctl', '--user', 'start', service])


def scan_payload(root, names):
    total = 0
    for name in names:
        p = root / name
        if not p.exists():
            raise ValueError(f'Missing payload: {p}')
        items = [p, *p.rglob('*')] if p.is_dir() else [p]
        for item in items:
            if item.is_symlink() or not (item.is_dir() or item.is_file()):
                raise ValueError(f'Payload requires explicit treatment of special file: {item}')
            if item.is_file():
                total += item.stat().st_size
    return total


def capture(profile_path, output):
    profile = read_json(profile_path)
    root = owned_root(profile)
    output = Path(output).absolute()
    if output.exists() or output.is_relative_to(root):
        raise ValueError('Use a new bundle directory outside the demo root')
    with exclusive(root):
        verify_commands(profile)
        before = boot_id()
        inventory = vm_inventory(profile)
        output.mkdir(parents=True, mode=0o700)
        stopping = False
        try:
            stopping = True
            stop_demo(profile)
            assert_quiescent(root)
            logical_bytes = scan_payload(root, profile['payload_paths'])
            archive = output / 'demo.tar.zst.partial'
            run(['tar', '--sparse', '--hard-dereference', '--zstd', '-cf', archive,
                 '-C', root, '--', *profile['payload_paths']], timeout=14400)
            archive.rename(output / 'demo.tar.zst')
            shutil.copyfile(__file__, output / 'recovery.py')
            shutil.copyfile(profile_path, output / 'profile.json')
            manifest = {'schema': SCHEMA, 'captured_at': datetime.datetime.now(
                datetime.timezone.utc).isoformat(), 'host_contract': host_contract(),
                'root': str(root), 'scope': profile['acceptance_scope'],
                'logical_bytes': logical_bytes, 'inventory': inventory,
                'sha256': {name: digest(output / name) for name in
                           ['demo.tar.zst', 'recovery.py', 'profile.json']}}
            write_json(output / 'manifest.json', manifest)
        finally:
            if stopping:
                start_demo(profile)
        verify_commands(profile)
        if boot_id() != before:
            raise RuntimeError('Physical-host boot ID changed')
        write_json(output / 'capture-verified.json', {'host_boot_id': before,
                   'scope': profile['acceptance_scope'], 'captured': True})
        print(f'CAPTURED {output}. Restore verification is still required.', flush=True)


def validate_bundle(bundle):
    bundle = Path(bundle).resolve()
    manifest = read_json(bundle / 'manifest.json')
    validate_manifest(manifest)
    for name, expected_hash in manifest['sha256'].items():
        if digest(bundle / name) != expected_hash:
            raise ValueError(f'Checksum mismatch: {name}; existing demo untouched')
    profile = read_json(bundle / 'profile.json')
    if profile['root'] != manifest['root']:
        raise ValueError('Bundle destination mismatch')
    return manifest, profile


def unpack(bundle, destination, allowed, archive_name='demo.tar.zst'):
    if archive_name == 'demo.tar.zst':
        manifest = read_json(bundle / 'manifest.json')
        if manifest.get('schema') == DEDUP_SCHEMA:
            return unpack_deduplicated(bundle, destination, allowed, manifest)
    proc = subprocess.Popen(['zstd', '-qdc', str(bundle / archive_name)], stdout=subprocess.PIPE)
    try:
        with tarfile.open(fileobj=proc.stdout, mode='r|') as archive:
            for member in archive:
                name = relative_path(member.name)
                if not any(name == p or p in name.parents for p in allowed):
                    raise ValueError(f'Archive member outside declared payload: {member.name}')
                if not (member.isfile() or member.isdir()):
                    raise ValueError(f'Unsupported archive member: {member.name}')
                archive.extract(member, destination, filter='data')
        proc.stdout.close()
        if proc.wait() != 0:
            raise RuntimeError('Archive decompression failed')
    finally:
        if proc.poll() is None:
            proc.terminate()
            proc.wait()


class VerifiedStream(io.RawIOBase):
    def __init__(self, source):
        self.source = source
        self.sha = hashlib.sha256()
        self.count = 0

    def read(self, size=-1):
        data = self.source.read(size)
        self.sha.update(data)
        self.count += len(data)
        return data


def restic_environment(bundle):
    return dict(os.environ, RESTIC_REPOSITORY=str(bundle / 'repository'),
                RESTIC_PASSWORD_FILE=str(bundle / 'repo-key'), GOMAXPROCS='6')


def unpack_deduplicated(bundle, destination, allowed, manifest):
    stream = manifest['stream']
    command = [str(bundle / 'restic'), '--no-cache', 'dump', stream['snapshot'], stream['path']]
    proc = subprocess.Popen(command, env=restic_environment(bundle), stdout=subprocess.PIPE)
    verified = VerifiedStream(proc.stdout)
    try:
        with tarfile.open(fileobj=verified, mode='r|') as archive:
            for member in archive:
                name = relative_path(member.name)
                if not any(name == p or p in name.parents for p in allowed):
                    raise ValueError(f'Archive member outside declared payload: {member.name}')
                if not (member.isfile() or member.isdir()):
                    raise ValueError(f'Unsupported archive member: {member.name}')
                archive.extract(member, destination, filter='data')
        # tar stops at its end marker. Hash trailing record padding too.
        while verified.read(8 << 20):
            pass
        if proc.wait() != 0:
            raise RuntimeError('Deduplicated stream read failed')
        if verified.count != stream['bytes'] or verified.sha.hexdigest() != stream['sha256']:
            raise ValueError('Decoded archive checksum mismatch; existing demo untouched')
    finally:
        proc.stdout.close()
        if proc.poll() is None:
            proc.terminate()
            proc.wait()


def exchange_payload(root, stage, backup, names):
    """Install staged files, restoring original files if any rename fails."""
    moved = []
    try:
        for name in names:
            current, previous, replacement = root / name, backup / name, stage / name
            previous.parent.mkdir(parents=True, exist_ok=True)
            current.parent.mkdir(parents=True, exist_ok=True)
            had_previous = current.exists()
            moved.append((current, previous, replacement, had_previous))
            if had_previous:
                current.rename(previous)
            replacement.rename(current)
    except Exception:
        for current, previous, replacement, had_previous in reversed(moved):
            if previous.exists():
                if current.exists():
                    replacement.parent.mkdir(parents=True, exist_ok=True)
                    current.rename(replacement)
                previous.rename(current)
            elif not had_previous and current.exists():
                replacement.parent.mkdir(parents=True, exist_ok=True)
                current.rename(replacement)
        raise


def restore(bundle, replace):
    if not replace:
        raise ValueError('Replacing the demo requires --replace-demo')
    bundle = Path(bundle).resolve()
    manifest, profile = validate_bundle(bundle)
    root = owned_root(profile)
    if bundle.is_relative_to(root):
        raise ValueError('Stage the recovery kit outside the demo installation')
    if manifest['host_contract'] != host_contract():
        raise ValueError('Host architecture, OS version or operator UID differs from this tested profile')
    # A writer may record data bytes from a full sparse archive readback. Older
    # manifests remain conservative by reserving the complete logical size.
    required_bytes = manifest.get('allocated_bytes', manifest['logical_bytes'])
    if type(required_bytes) is not int or not 0 <= required_bytes <= manifest['logical_bytes']:
        raise ValueError('Invalid allocated byte count')
    if shutil.disk_usage(root.parent).free < required_bytes + (10 << 30):
        raise ValueError('Insufficient disk space to stage a verified replacement')
    before = boot_id()
    with exclusive(root), tempfile.TemporaryDirectory(prefix='.demo-restore-', dir=root.parent) as tmp:
        stage = Path(tmp)
        unpack(bundle, stage, [relative_path(x) for x in profile['payload_paths']])
        if 'updates.tar.zst' in manifest['sha256']:
            unpack(bundle, stage, [relative_path(x) for x in profile['payload_paths']], 'updates.tar.zst')
        scan_payload(stage, profile['payload_paths'])
        for command in profile.get('host_preflight_commands', []):
            run([argument.replace('{stage}', str(stage)) for argument in command], timeout=120)
        # Doctor must inspect the runtime shipped in this kit, including QEMU.
        run(['env', 'PATH=' + str(stage / 'runtime/qemu-10.2.4/bin') + ':' + os.environ['PATH'],
             stage / 'runtime/bin/vm', 'doctor'])
        backup = root / 'replaced' / datetime.datetime.now(datetime.timezone.utc).strftime('%Y%m%dT%H%M%S.%fZ')
        backup.mkdir(parents=True)
        exchanged = False
        previous_inventory = vm_inventory(profile)
        try:
            write_json(root / 'restore-result.json', {
                'result': 'IN_PROGRESS', 'previous_state': str(backup),
                'bundle_sha256': payload_digest(manifest),
                'bundle_fingerprint': bundle_fingerprint(manifest)})
            stop_demo(profile, replacement=True)
            exchange_payload(root, stage, backup, profile['payload_paths'])
            exchanged = True
            start_demo(profile)
            verify_commands(profile)
        except Exception as restore_error:
            write_json(root / 'restore-result.json', {
                'result': 'FAILED', 'error': str(restore_error),
                'previous_state': str(backup), 'previous_demo_ready': False,
                'bundle_fingerprint': bundle_fingerprint(manifest)})
            if exchanged:
                # Preserve failed replacement state for diagnosis and restore the
                # previous installation only after its VMs are confirmed stopped.
                stop_demo(profile, replacement=True)
                failed = backup / 'failed-replacement'
                failed.mkdir()
                exchange_payload(root, backup, failed, profile['payload_paths'])
            try:
                if previous_inventory:
                    start_demo(profile)
                else:
                    # A failed replacement must not create VMs in a previously
                    # empty catalog from its retained stack declaration.
                    run(['systemctl', '--user', 'start', profile['daemon_service']])
                    for service in profile.get('sidecar_services', []):
                        run(['systemctl', '--user', 'start', service])
            except Exception as restart_error:
                raise RuntimeError(f'Restore failed and prior demo restart failed; saved state: {backup}') from restart_error
            raise RuntimeError(f'Restore failed; previous files restored and startup completed. Saved state: {backup}') from restore_error
        if boot_id() != before:
            raise RuntimeError('Physical-host boot ID changed')
        record = {'restored_at': datetime.datetime.now(datetime.timezone.utc).isoformat(),
                  'host_boot_id': before, 'bundle_sha256': payload_digest(manifest),
                  'bundle_fingerprint': bundle_fingerprint(manifest),
                  'scope': manifest['scope'], 'result': 'READY', 'previous_state': str(backup)}
        write_json(root / 'restore-result.json', record)
        print(json.dumps(record, indent=2), flush=True)


def remote_restore(bundle, target, replace, staged=False):
    if not replace:
        raise ValueError('Replacing the demo requires --replace-demo')
    if not re.fullmatch(r'[A-Za-z0-9_][A-Za-z0-9_.@-]*', target):
        raise ValueError('Use a trusted SSH config alias or user@hostname')
    ssh = ['ssh', '-o', 'BatchMode=yes', '-o', 'StrictHostKeyChecking=yes', target]
    if staged:
        if not Path(bundle).is_absolute() or '\n' in str(bundle):
            raise ValueError('A remote bundle must have an absolute path')
        manifest = json.loads(run(ssh + [shlex.join(['cat', str(Path(bundle) / 'manifest.json')])], capture=True).stdout)
        validate_manifest(manifest)
    else:
        manifest, _ = validate_bundle(bundle)
    identifier = bundle_fingerprint(manifest)[:20]
    remote = '.cache/dante-demo-kits/' + identifier
    if not staged:
        run(ssh + ['umask 077; mkdir -p ' + shlex.quote(remote)])
        # The destination uses only a fixed prefix and a checksum. Avoid
        # --protect-args, which the macOS system openrsync does not support.
        run(['rsync', '-a', '--partial', '-e',
             'ssh -o BatchMode=yes -o StrictHostKeyChecking=yes',
             str(Path(bundle).resolve()) + '/', target + ':' + remote + '/'], timeout=14400)
    remote_home = run(ssh + ['pwd'], capture=True).stdout.strip()
    if not remote_home.startswith('/') or '\n' in remote_home:
        raise ValueError('Could not resolve the remote home directory')
    remote_absolute = str(bundle) if staged else remote_home + '/' + remote
    args = ['python3', remote_absolute + '/recovery.py', 'restore', '--bundle', remote_absolute]
    if replace:
        args += ['--replace-demo']
    # Store output remotely rather than attaching a pipe that breaks on SSH loss.
    print('Remote restore log: ' + remote_absolute + '/restore.log', flush=True)
    started = float(run(ssh + ['date +%s'], capture=True).stdout.strip())
    command = ['systemd-run', '--user', '--unit=dante-demo-restore-' + identifier,
               '--collect', '--wait', '--property=WorkingDirectory=' + remote_home,
               '--property=StandardOutput=append:' + remote_absolute + '/restore.log',
               '--property=StandardError=append:' + remote_absolute + '/restore.log', *args]
    run(ssh + [shlex.join(command)], timeout=14400)
    record_path = str(Path(manifest['root']) / 'restore-result.json')
    record = json.loads(run(ssh + [shlex.join(['cat', record_path])], capture=True).stdout)
    if (record.get('result') != 'READY'
            or record.get('bundle_sha256') != payload_digest(manifest)
            or record.get('bundle_fingerprint') != bundle_fingerprint(manifest)
            or datetime.datetime.fromisoformat(record.get('restored_at', '1970-01-01T00:00:00+00:00')).timestamp() < started):
        raise RuntimeError('Remote job ended without a fresh READY record for this bundle')
    print(json.dumps(record, indent=2), flush=True)


def main():
    os.umask(0o077)
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest='command', required=True)
    c = commands.add_parser('capture')
    c.add_argument('--profile', required=True)
    c.add_argument('--output', required=True)
    r = commands.add_parser('restore')
    source = r.add_mutually_exclusive_group(required=True)
    source.add_argument('--bundle')
    source.add_argument('--remote-bundle', help='Use a kit already present on the SSH target')
    r.add_argument('--replace-demo', action='store_true')
    r.add_argument('--ssh')
    v = commands.add_parser('verify')
    v.add_argument('--profile', required=True)
    args = parser.parse_args()
    if args.command == 'capture':
        capture(args.profile, args.output)
    elif args.command == 'restore' and args.ssh:
        remote_restore(args.remote_bundle or args.bundle, args.ssh, args.replace_demo, bool(args.remote_bundle))
    elif args.command == 'restore':
        if args.remote_bundle:
            raise ValueError('--remote-bundle requires --ssh')
        restore(args.bundle, args.replace_demo)
    else:
        profile = read_json(args.profile)
        owned_root(profile)
        verify_commands(profile)


if __name__ == '__main__':
    try:
        main()
    except (ValueError, RuntimeError, OSError, subprocess.SubprocessError) as error:
        print(f'FAILED: {error}', file=sys.stderr, flush=True)
        raise SystemExit(1)
