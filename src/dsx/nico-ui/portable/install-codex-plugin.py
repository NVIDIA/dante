#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Install the bundled plugin using Codex's supported local marketplace CLI."""

import argparse
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile

import codex_nvcf
import codex_nvcf_compat
import codex_demo_access


PLUGIN = "dsx-codex-plugin"
MARKETPLACE = "dsx-demo"
OWNER = "DSX demo installer v1\n"


class InstallError(Exception):
    pass


def codex_executable(env):
    selected = env.get('DSX_CODEX_BIN') or shutil.which('codex')
    if selected:
        return selected
    candidates = [Path('/usr/lib/chatgpt/resources/codex'),
                  Path('/Applications/Codex.app/Contents/Resources/codex'),
                  Path('/Applications/ChatGPT.app/Contents/Resources/codex')]
    app = env.get('DSX_CODEX_APP')
    if app:
        candidates.insert(0, Path(app) / 'Contents/Resources/codex' if app.endswith('.app') else
                          Path(app).resolve().parent / 'resources/codex')
    return next((str(path) for path in candidates if path.is_file() and os.access(path, os.X_OK)), None)


def codex_json(executable, *arguments, env=None):
    try:
        result = subprocess.run([executable, "plugin", *arguments, "--json"],
                                capture_output=True, text=True, timeout=120, env=env)
    except (OSError, subprocess.TimeoutExpired) as exc:
        raise InstallError(f"Could not run Codex: {exc}") from exc
    if result.returncode:
        raise InstallError(f"codex plugin {' '.join(arguments)} failed:\n{result.stderr.strip() or result.stdout.strip()}")
    try:
        return json.loads(result.stdout)
    except ValueError as exc:
        raise InstallError("Codex returned unexpected output. Use a CLI with plugin marketplace support.") from exc


def install(bundle, env, announce_launch=True):
    executable = codex_executable(env)
    if not executable:
        raise InstallError("Codex CLI not found. Install a Codex CLI with plugin marketplace support, then rerun.\n"
                           "If installed outside PATH, set DSX_CODEX_BIN=/absolute/path/to/codex.")
    source = bundle / "codex-marketplace"
    manifest = json.loads((source / f"plugins/{PLUGIN}/.codex-plugin/plugin.json").read_text())
    marketplace_manifest = json.loads((source / ".agents/plugins/marketplace.json").read_text())
    if manifest.get("name") != PLUGIN or marketplace_manifest.get("name") != MARKETPLACE:
        raise InstallError("The bundled plugin or marketplace has an unexpected name. Extract the zip again.")
    codex_dir = Path(env.get("CODEX_HOME") or Path.home() / ".codex").expanduser().resolve()
    if env.get('DSX_CODEX_BACKEND') == 'nvcf':
        codex_dir.mkdir(parents=True, exist_ok=True, mode=0o700)
    destination = codex_dir / "dsx-demo/marketplace"
    marketplaces = codex_json(executable, "marketplace", "list", env=env).get("marketplaces", [])
    matching = [item for item in marketplaces if item.get("name") == MARKETPLACE]
    if matching and Path(matching[0]["root"]).resolve() != destination:
        raise InstallError(f"A different '{MARKETPLACE}' marketplace is already registered at {matching[0]['root']}. "
                           "Remove that marketplace through Codex before installing this bundle.")
    installed = codex_json(executable, "list", env=env).get("installed", [])
    duplicates = [item for item in installed if item.get("name") == PLUGIN
                  and item.get("marketplaceName") != MARKETPLACE and item.get("enabled")]
    if duplicates:
        previous = duplicates[0]["marketplaceName"]
        raise InstallError(f"{PLUGIN} is already enabled from '{previous}'. To switch to this bundle, run:\n"
                           f"  codex plugin remove {PLUGIN}@{previous}\nThen rerun this installer.")
    marker = destination / ".dsx-demo-installer"
    if destination.exists() and (not marker.is_file() or marker.read_text() != OWNER):
        raise InstallError(f"{destination} contains files not managed by this installer. Move it aside first.")
    destination.parent.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(prefix=".install-", dir=destination.parent) as temporary:
        stage = Path(temporary) / "marketplace"
        # Only bundle source is copied; no credentials, connection registry, or
        # unrelated Codex settings are replaced. Codex itself manages its cache.
        if any(path.is_symlink() for path in source.rglob("*")):
            raise InstallError("The bundled marketplace contains symlinks. Extract the zip again.")
        shutil.copytree(source, stage)
        (stage / ".dsx-demo-installer").write_text(OWNER)
        backup = Path(temporary) / "previous"
        if destination.exists():
            destination.rename(backup)
        try:
            stage.rename(destination)
        except OSError:
            if backup.exists():
                backup.rename(destination)
            raise
        if not matching:
            codex_json(executable, "marketplace", "add", str(destination), env=env)
        codex_json(executable, "add", f"{PLUGIN}@{MARKETPLACE}", env=env)
    state = codex_json(executable, "list", "--marketplace", MARKETPLACE, env=env)
    expected_source = destination / "plugins" / PLUGIN
    verified = any(item.get("name") == PLUGIN and item.get("marketplaceName") == MARKETPLACE
                   and item.get("version") == manifest["version"] and item.get("enabled")
                   and item.get("source", {}).get("source") == "local"
                   and Path(item["source"].get("path", "")).resolve() == expected_source
                   for item in state.get("installed", []))
    if not verified:
        raise InstallError("Codex did not report the bundled version as enabled. Run codex plugin list to inspect it.")
    print(f"Installed {PLUGIN}@{MARKETPLACE} ({manifest['version']}).")
    print(f"Plugin source: {expected_source}")
    prepare_demo(env, installed_cache(codex_dir, state))
    if announce_launch:
        print("Run bash launch-codex.sh, then use $dsx-demo in the opened workspace.")
        print("Keep the extracted bundle for its launchers; the installed plugin and prepared workspace are independent copies.")


def installed_cache(codex_dir, state):
    entries = [item for item in state.get('installed', [])
               if item.get('name') == PLUGIN and item.get('marketplaceName') == MARKETPLACE and item.get('enabled')]
    if len(entries) != 1:
        raise InstallError('Run bash install-codex-plugin.sh first.')
    cache = (codex_dir / 'plugins/cache' / MARKETPLACE / PLUGIN / entries[0]['version']).resolve()
    if not cache.is_relative_to(codex_dir / 'plugins/cache') or not (cache / 'scripts/dsx_demo.py').is_file():
        raise InstallError('Installed DSX plugin cache is missing or invalid; reinstall it.')
    return cache


def prepare_demo(env, cache):
    """Save the chosen profile and bake a credential-free page before inference."""
    sys.path.insert(0, str(cache / 'scripts'))
    from codex_desktop import LaunchError, dsx_environment_config, load_dsx_connection, private_write
    from dsx_demo import prepare_workspace
    from nico_common import atomic_json, locked_file, registry_path
    from nico_connections import load

    codex_dir = Path(env.get('CODEX_HOME') or Path.home() / '.codex').expanduser().resolve()
    if env.get('DSX_CODEX_BACKEND') == 'nvcf':
        codex_nvcf.configure(env)
    name = env.get('DSX_CODEX_CONNECTION', '').strip()
    source = Path(env['DSX_CODEX_CONNECTIONS_FILE']).expanduser().resolve() if env.get('DSX_CODEX_CONNECTIONS_FILE') else registry_path()
    registry = source
    if name:
        try:
            profile = load_dsx_connection(name, source)
        except LaunchError as exc:
            raise InstallError(str(exc)) from exc
        registry = codex_dir / 'dsx-demo/connections.json'
        config = codex_dir / 'config.toml'
        original = config.read_text() if config.exists() else ''
        updated = dsx_environment_config(original, registry)
        with locked_file(registry):
            data = load(registry)
            data['connections'][name] = profile
            data['default'] = name
            atomic_json(registry, data)
        if updated != original:
            private_write(config.with_name('config.before-dsx-demo.toml'), original)
            private_write(config, updated)
    elif env.get('DSX_CODEX_CONNECTIONS_FILE'):
        raise InstallError('Set DSX_CODEX_CONNECTION when selecting a source registry.')
    workspace = Path(env.get('DSX_CODEX_WORKSPACE') or codex_dir / 'dsx-demo/workspace').expanduser().resolve()
    prepare_workspace(workspace, registry)
    codex_demo_access.configure(codex_dir, workspace)
    print(f'Demo workspace ready: {workspace}')
    print('Demo workspace: network access enabled; workspace filesystem restrictions retained.')
    if not load(registry)['connections']:
        print('No saved connections yet. Use $nico-connect in your regular Codex app first, then rerun setup.')
    return workspace


def launch(env, prepare_only=False, check=False, stop_tunnel=False):
    codex_dir = Path(env.get('CODEX_HOME') or Path.home() / '.codex').expanduser().resolve()
    nvcf = env.get('DSX_CODEX_BACKEND') == 'nvcf'
    if stop_tunnel and not nvcf:
        raise InstallError('--stop-tunnel requires DSX_CODEX_BACKEND=nvcf.')
    if stop_tunnel:
        codex_nvcf_compat.stop(codex_dir / 'dsx-demo/nvcf')
        codex_demo_access.hq_tunnel(env, stop=True)
        result = codex_nvcf.control(codex_nvcf.settings_from_env(env), codex_dir / 'dsx-demo/nvcf', 'exit')
        if result.returncode:
            raise InstallError('This NVCF profile has no running tunnel, or it could not be stopped.')
        print('Stopped this NVCF profile\'s SSH tunnel.')
        return
    executable = codex_executable(env)
    if not executable:
        raise InstallError('Codex CLI not found; set DSX_CODEX_BIN in demo.env.')
    state = codex_json(executable, 'list', '--marketplace', MARKETPLACE, env=env)
    cache = installed_cache(codex_dir, state)
    workspace = prepare_demo(env, cache)
    if prepare_only:
        return
    codex_demo_access.hq_tunnel(env)
    if nvcf:
        settings = codex_nvcf.settings_from_env(env)
        transport_state = codex_dir / 'dsx-demo/nvcf'
        codex_nvcf.connect(settings, transport_state)
        codex_nvcf.check(settings, transport_state, inference=not settings['history_compat'])
        if settings['history_compat']:
            codex_nvcf_compat.start(settings, transport_state)
            codex_nvcf.check(settings, transport_state, inference=True, through_compat=True)
            print('Qwen picker compatibility active on this computer; server configuration unchanged.')
        else:
            codex_nvcf_compat.stop(transport_state)
    from codex_desktop import LaunchError, find_app
    try:
        app = find_app(env.get('DSX_CODEX_APP') or None)
    except LaunchError as exc:
        raise InstallError(str(exc)) from exc
    app_data = codex_dir / 'dsx-demo/app-data'
    launch_env = {key: value for key, value in env.items() if not key.startswith('NICO_')}
    launch_env.update(CODEX_HOME=str(codex_dir), CODEX_ELECTRON_USER_DATA_PATH=str(app_data))
    launch_env.pop('ELECTRON_RUN_AS_NODE', None)
    launch_env.pop('CODEX_PROFILE', None)
    if nvcf:
        launch_env['CODEX_CA_CERTIFICATE'] = str(transport_state / 'ca.crt')
        launch_env.pop('CODEX_CLI_PATH', None)
    codex_demo_access.check(codex_demo_access.desktop_backend(app), launch_env, workspace,
                            cache, env.get('DSX_CODEX_CONNECTION') or None)
    if check:
        return
    arguments = [f'--user-data-dir={app_data}', f'--open-project={workspace}']
    if sys.platform == 'darwin' and app.suffix == '.app':
        command = ['/usr/bin/open', '-n', '--env', f'CODEX_HOME={codex_dir}',
                   '--env', f'CODEX_ELECTRON_USER_DATA_PATH={app_data}']
        if nvcf:
            command.extend(['--env', 'CODEX_CA_CERTIFICATE=' + launch_env['CODEX_CA_CERTIFICATE']])
        command.extend([str(app), '--args', *arguments])
    else:
        command = [str(app), *arguments]
    with (codex_dir / 'dsx-demo/desktop.log').open('ab') as log:
        process = subprocess.Popen(command, env=launch_env, stdin=subprocess.DEVNULL,
                                   stdout=log, stderr=log, start_new_session=True)
    try:
        if process.wait(timeout=2):
            raise InstallError('Codex exited during launch; inspect dsx-demo/desktop.log in CODEX_HOME.')
    except subprocess.TimeoutExpired:
        pass
    print('Codex launch requested. In the demo workspace, use $dsx-demo.')


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--launch', action='store_true')
    modes = parser.add_mutually_exclusive_group()
    modes.add_argument('--prepare-only', action='store_true')
    modes.add_argument('--check', action='store_true', help='Check all prepared questions in the desktop sandbox and configured NVCF connectivity without opening Codex')
    modes.add_argument('--stop-tunnel', action='store_true', help='Stop this profile\'s NVCF and HQ DSX tunnels')
    args = parser.parse_args()
    if (args.check or args.stop_tunnel or args.prepare_only) and not args.launch:
        parser.error('Use launch-codex.sh for --prepare-only, --check or --stop-tunnel.')
    try:
        env = codex_nvcf.select_environment(os.environ)
        if args.launch:
            if not args.stop_tunnel:
                install(Path(__file__).resolve().parent, env, announce_launch=False)
            launch(env, args.prepare_only, args.check, args.stop_tunnel)
        else:
            install(Path(__file__).resolve().parent, env)
    except (InstallError, codex_nvcf.NvcfError, codex_nvcf_compat.CompatibilityError,
            codex_demo_access.AccessError, OSError, ValueError, KeyError, subprocess.TimeoutExpired) as exc:
        parser.exit(1, f"Plugin installation failed: {exc}\n")


if __name__ == "__main__":
    main()
