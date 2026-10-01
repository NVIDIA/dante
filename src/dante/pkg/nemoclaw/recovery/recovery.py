# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""DANTE-owned boot orchestration; native NemoClaw owns sandbox recovery."""
import hashlib
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import urllib.request

ROOT = Path('/var/lib/dante/nemoclaw-recovery')
UNITS = Path('/etc/systemd/system')
MARKER = '# DANTE_NEMOCLAW_RECOVERY=1'


def identity(sandbox):
    return 'dante-nemoclaw-' + hashlib.sha256(sandbox.encode()).hexdigest()[:16]


def command(*args, **kwargs):
    return subprocess.run(args, check=True, timeout=kwargs.pop('timeout', 60), **kwargs)


def owned_unit(path):
    if path.exists() and MARKER not in path.read_text().splitlines():
        raise RuntimeError(f'Refusing to replace unrelated service {path}')


def install_unit(name, body):
    path = UNITS / (name + '.service')
    owned_unit(path)
    path.write_text(MARKER + '\n' + body)
    path.chmod(0o644)


def install(sandbox, cli, dashboard_port, proxy_script, proxy_args):
    if not Path('/run/systemd/system').is_dir():
        raise RuntimeError('Boot recovery requires a systemd Linux host')
    if not Path(cli).is_absolute() or not os.access(cli, os.X_OK):
        raise RuntimeError('Boot recovery requires an executable absolute NemoClaw CLI path')
    name = identity(sandbox)
    directory = ROOT / name
    for unit in (name, name + '-proxy'):
        owned_unit(UNITS / (unit + '.service'))
    directory.mkdir(parents=True, exist_ok=True, mode=0o700)
    directory.chmod(0o700)
    (directory / 'recovery.py').write_text(SOURCE)
    config = dict(sandbox=sandbox, cli=cli, dashboard_port=int(dashboard_port), proxy_args=proxy_args)
    (directory / 'config.json').write_text(json.dumps(config))
    (directory / 'config.json').chmod(0o600)
    if proxy_script:
        shutil.copyfile(proxy_script, directory / 'proxy.py')
        install_unit(name + '-proxy', f'''[Unit]
Description=DANTE NemoClaw inference proxy
After=network-online.target
Wants=network-online.target
StartLimitIntervalSec=0
[Service]
ExecStart=/usr/bin/python3 {directory}/recovery.py proxy {directory}
Restart=on-failure
RestartSec=5
UMask=0077
[Install]
WantedBy=multi-user.target
''')
        command('systemctl', 'daemon-reload')
        command('systemctl', 'enable', '--now', name + '-proxy.service')
    install_unit(name, f'''[Unit]
Description=DANTE NemoClaw boot recovery
Wants=network-online.target user@0.service
Requires=docker.service
After=network-online.target docker.service user@0.service {name}-proxy.service
StartLimitIntervalSec=0
[Service]
Type=oneshot
RemainAfterExit=yes
Environment=HOME=/root
Environment=PATH=/root/.local/bin:/usr/local/bin:/usr/bin:/bin
Environment=XDG_RUNTIME_DIR=/run/user/0
Environment=DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/0/bus
ExecStart=/usr/bin/python3 {directory}/recovery.py run {directory}
Restart=on-failure
RestartSec=15
TimeoutStartSec=600
UMask=0077
[Install]
WantedBy=multi-user.target
''')
    command('systemctl', 'enable', 'docker.service')
    command('systemctl', '--user', 'enable', 'nemoclaw-openshell-gateway.service')
    command('systemctl', 'daemon-reload')
    command('systemctl', 'enable', name + '.service')
    # Also exercise the exact boot path during deployment. RemainAfterExit keeps
    # native forward processes alive until destroy stops this owned service.
    command('systemctl', 'restart', name + '.service', timeout=620)
    print('DANTE boot recovery enabled:', name, flush=True)


def remove(sandbox):
    name = identity(sandbox)
    for unit in (name, name + '-proxy'):
        path = UNITS / (unit + '.service')
        owned_unit(path)
        if path.exists():
            command('systemctl', 'disable', '--now', path.name)
            path.unlink()
    command('systemctl', 'daemon-reload')
    directory = ROOT / name
    if directory.exists():
        shutil.rmtree(directory)


def recover(directory):
    config = json.loads((directory / 'config.json').read_text())
    receipt = directory / 'ready.json'
    receipt.unlink(missing_ok=True)
    command('docker', 'info', stdout=subprocess.DEVNULL)
    command('systemctl', '--user', 'is-active', '--quiet', 'nemoclaw-openshell-gateway.service')
    # Preserve native identity, policy and pairing checks. Do not change the
    # OpenShell-owned container restart policy or rerun onboarding on boot.
    command(config['cli'], 'sandbox', 'start', config['sandbox'], timeout=480,
            stdin=subprocess.DEVNULL)
    if config['dashboard_port']:
        opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
        with opener.open(f"http://127.0.0.1:{config['dashboard_port']}/", timeout=15) as response:
            if response.status != 200:
                raise RuntimeError('Recovered dashboard did not return HTTP 200')
    receipt.write_text(json.dumps(dict(boot_id=Path('/proc/sys/kernel/random/boot_id').read_text().strip(),
                                      sandbox=config['sandbox'], status='ready')))


def main():
    action = sys.argv[1]
    if action == 'install':
        install(*sys.argv[2:6], sys.argv[6:])
    elif action == 'remove':
        remove(sys.argv[2])
    elif action == 'run':
        recover(Path(sys.argv[2]))
    elif action == 'proxy':
        directory = Path(sys.argv[2])
        config = json.loads((directory / 'config.json').read_text())
        os.execv('/usr/bin/python3', ['/usr/bin/python3', str(directory / 'proxy.py'), *config['proxy_args']])
    else:
        raise ValueError('Unknown recovery action')


if __name__ == '__main__':
    main()
