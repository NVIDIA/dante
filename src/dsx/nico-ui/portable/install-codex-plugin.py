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
import tempfile


PLUGIN = "dsx-codex-plugin"
MARKETPLACE = "dsx-demo"
OWNER = "DSX demo installer v1\n"


class InstallError(Exception):
    pass


def codex_json(executable, *arguments):
    try:
        result = subprocess.run([executable, "plugin", *arguments, "--json"],
                                capture_output=True, text=True, timeout=120)
    except (OSError, subprocess.TimeoutExpired) as exc:
        raise InstallError(f"Could not run Codex: {exc}") from exc
    if result.returncode:
        raise InstallError(f"codex plugin {' '.join(arguments)} failed:\n{result.stderr.strip() or result.stdout.strip()}")
    try:
        return json.loads(result.stdout)
    except ValueError as exc:
        raise InstallError("Codex returned unexpected output. Use a CLI with plugin marketplace support.") from exc


def install(bundle, env):
    executable = env.get("DSX_CODEX_BIN") or shutil.which("codex")
    if not executable:
        raise InstallError("Codex CLI not found. Install a Codex CLI with plugin marketplace support, then rerun.\n"
                           "If installed outside PATH, set DSX_CODEX_BIN=/absolute/path/to/codex.")
    source = bundle / "codex-marketplace"
    manifest = json.loads((source / f"plugins/{PLUGIN}/.codex-plugin/plugin.json").read_text())
    marketplace_manifest = json.loads((source / ".agents/plugins/marketplace.json").read_text())
    if manifest.get("name") != PLUGIN or marketplace_manifest.get("name") != MARKETPLACE:
        raise InstallError("The bundled plugin or marketplace has an unexpected name. Extract the zip again.")
    codex_dir = Path(env.get("CODEX_HOME") or Path.home() / ".codex").expanduser().resolve()
    destination = codex_dir / "dsx-demo/marketplace"
    marketplaces = codex_json(executable, "marketplace", "list").get("marketplaces", [])
    matching = [item for item in marketplaces if item.get("name") == MARKETPLACE]
    if matching and Path(matching[0]["root"]).resolve() != destination:
        raise InstallError(f"A different '{MARKETPLACE}' marketplace is already registered at {matching[0]['root']}. "
                           "Remove that marketplace through Codex before installing this bundle.")
    installed = codex_json(executable, "list").get("installed", [])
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
            codex_json(executable, "marketplace", "add", str(destination))
        codex_json(executable, "add", f"{PLUGIN}@{MARKETPLACE}")
    state = codex_json(executable, "list", "--marketplace", MARKETPLACE)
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
    print("Start a new Codex task. Use $nico-connect to configure your NICo deployment, then $dsx-demo.")
    print("You can delete the extracted bundle after installing the plugin; keep it to run the web app.")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.parse_args()
    try:
        install(Path(__file__).resolve().parent, os.environ)
    except (InstallError, OSError, ValueError, KeyError) as exc:
        parser.exit(1, f"Plugin installation failed: {exc}\n")


if __name__ == "__main__":
    main()
