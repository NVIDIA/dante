#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Launch the normal Codex desktop or an isolated, direct custom provider instance."""

from __future__ import annotations

import argparse
import json
import os
from pathlib import Path
import re
import shlex
import shutil
import subprocess
import sys
import tempfile
from urllib.parse import urlsplit

NEMOTRON_MODEL = "nvidia/nvidia/nemotron-3-super-v3"
NEMOTRON_NAME = "Nemotron 3 Super v3 (NVIDIA)"
NEMOTRON_BASE_URL = "https://inference-api.nvidia.com/v1"
DSX_SKILL_ROUTING = """For DSX questions, select the relevant installed dsx-codex-plugin skill and read its SKILL.md before choosing service tools or answering. Use the file paths supplied in the available-skills list or the DSX picker. NICo inventory and tenants use nico; health uses nico-health; saved connections use nico-connect; guided provisioning uses nico-onboarding; LaunchLayer, VMaaS and RMS use their corresponding skills. Follow the skill's bundled reader workflow. Never invent tool names, MCP resources or API routes. Read only supporting references needed for the current task. Preserve the user's target, scope and authorization."""


class LaunchError(Exception):
    pass


def private_write(path: Path, text: str) -> None:
    """Replace atomically without making credentials or app state world-readable."""
    path.parent.mkdir(parents=True, exist_ok=True, mode=0o700)
    fd, temporary = tempfile.mkstemp(dir=path.parent, prefix=".desktop-")
    try:
        with os.fdopen(fd, "w") as stream:
            stream.write(text)
        os.replace(temporary, path)
    finally:
        if os.path.exists(temporary):
            os.unlink(temporary)


def key_command(key_file: str, env_key: str) -> list[str]:
    # Pass the path and variable name as positional arguments, never shell code.
    # A dedicated descriptor excludes startup banners from the token output.
    inner = 'source "$1" || exit; value="${!2}"; test -n "$value" || exit 1; printf %s "$value" >&3'
    outer = (
        "exec /bin/bash --noprofile --norc -ic " + shlex.quote(inner)
        + ' codex-provider-key "$1" "$2" 3>&1 >/dev/null 2>/dev/null'
    )
    return ["--noprofile", "--norc", "-c", outer, "codex-provider-auth", key_file, env_key]


def check_key(settings: dict) -> None:
    if settings["no_auth"]:
        return
    if settings["key_file"]:
        try:
            result = subprocess.run(
                ["/bin/bash", *key_command(settings["key_file"], settings["env_key"])],
                capture_output=True, timeout=10, check=False,
            )
        except (OSError, subprocess.TimeoutExpired) as exc:
            raise LaunchError("Could not read the credential source within 10 seconds") from exc
        key = result.stdout if result.returncode == 0 else b""
    else:
        key = os.environ.get(settings["env_key"], "").encode()
    if not key or any(c <= 32 or c == 127 for c in key):
        raise LaunchError(f"{settings['env_key']} is missing or invalid in the credential source")


def catalog(settings: dict) -> str:
    return json.dumps({"models": [{
        "slug": settings["model"], "display_name": settings["display_name"],
        "description": "Custom provider for this desktop instance.",
        "default_reasoning_level": "medium", "supported_reasoning_levels": [],
        "shell_type": "unified_exec", "visibility": "list", "supported_in_api": True,
        "priority": 0,
        "base_instructions": "You are Codex, a coding assistant. Complete the user's task, follow repository instructions, use available tools, verify changes, and report results honestly and concisely.",
        "support_verbosity": False, "apply_patch_tool_type": None,
        "truncation_policy": {"mode": "tokens", "limit": 10000},
        "context_window": settings["context_window"], "effective_context_window_percent": 95,
        "input_modalities": ["text"], "supports_search_tool": False,
        "use_responses_lite": False, "experimental_supported_tools": [],
    }]}, indent=2) + "\n"


def configuration(settings: dict, catalog_path: Path) -> str:
    def quote(value):
        return json.dumps(value, ensure_ascii=False)
    text = (
        "# Managed by dsx-codex-plugin/scripts/codex_desktop.py.\n"
        f"model = {quote(settings['model'])}\n"
        'model_provider = "custom"\n'
        f"model_catalog_json = {quote(str(catalog_path))}\n"
        f"model_context_window = {settings['context_window']}\n"
        "model_supports_reasoning_summaries = false\n"
        "\n[model_providers.custom]\n"
        f"name = {quote(settings['display_name'])}\n"
        f"base_url = {quote(settings['base_url'])}\n"
        'wire_api = "responses"\n'
        "supports_websockets = false\n"
    )
    if not settings["no_auth"]:
        if settings["key_file"]:
            text += (
                "\n[model_providers.custom.auth]\n"
                'command = "/bin/bash"\n'
                f"args = {quote(key_command(settings['key_file'], settings['env_key']))}\n"
                "timeout_ms = 10000\nrefresh_interval_ms = 0\n"
            )
        else:
            text += f"env_key = {quote(settings['env_key'])}\n"
    return text


def update_nemotron(root: Path, settings: dict) -> dict:
    """Update only the preset's model identity, preserving all other instance state."""
    if settings["base_url"].rstrip("/") != NEMOTRON_BASE_URL:
        raise LaunchError("--update-preset requires the NVIDIA inference endpoint")
    if settings["model"] not in {"nvidia/nvidia/nemotron-3.5-lightning", NEMOTRON_MODEL}:
        raise LaunchError("--update-preset only upgrades a recognized Nemotron preset")
    paths = [root / "codex/config.toml", root / "codex/models.json", root / "backend.json"]
    original = [path.read_text() for path in paths]
    # Only touch the root model assignment; project/plugin tables can also have
    # model fields. Refuse unexpected layouts instead of rewriting user settings.
    sections = re.split(r"(?m)(?=^\[)", original[0], maxsplit=1)
    pattern = r"(?m)^(model[ \t]*=[ \t]*)" + re.escape(json.dumps(settings["model"])) + r"([ \t]*(?:#.*)?)$"
    sections[0], count = re.subn(pattern, lambda m: m[1] + json.dumps(NEMOTRON_MODEL) + m[2], sections[0])
    if count != 1 or not re.search(r'(?m)^model_provider\s*=\s*"custom"\s*(?:#.*)?$', sections[0]):
        raise LaunchError("The instance's model/provider settings were edited; restore them before updating the preset")
    config = "".join(sections)
    table = re.search(r"(?ms)^\[model_providers\.custom\][ \t]*\n(.*?)(?=^\[|\Z)", config)
    if not table:
        raise LaunchError("The custom provider table is missing")
    provider, count = re.subn(
        r"(?m)^(name[ \t]*=[ \t]*)" + re.escape(json.dumps(settings["display_name"], ensure_ascii=False)) + r"([ \t]*(?:#.*)?)$",
        lambda m: m[1] + json.dumps(NEMOTRON_NAME) + m[2], table[1],
    )
    if count != 1:
        raise LaunchError("The custom provider name was edited; restore it before updating the preset")
    config = config[:table.start(1)] + provider + config[table.end(1):]
    models = json.loads(original[1])
    matches = [model for model in models["models"] if model["slug"] == settings["model"]]
    if len(matches) != 1:
        raise LaunchError("Expected exactly one preset model in the instance catalog")
    matches[0].update(slug=NEMOTRON_MODEL, display_name=NEMOTRON_NAME)
    updated = dict(settings, model=NEMOTRON_MODEL, display_name=NEMOTRON_NAME)
    desired = [config, json.dumps(models, indent=2) + "\n", json.dumps(updated, indent=2) + "\n"]
    if desired != original:
        backup = Path(tempfile.mkdtemp(prefix="before-model-update-", dir=root))
        for path, content in zip(paths, original):
            private_write(backup / path.relative_to(root), content)
        try:
            for path, content in zip(paths, desired):
                private_write(path, content)
        except OSError:
            for path, content in zip(paths, original):
                private_write(path, content)
            raise
        print(f"Updated Nemotron preset. Previous files: {backup}")
        print("Restart the custom desktop and use a new task to load the new model.")
    return updated


def update_context_window(root: Path, settings: dict, tokens: int) -> dict:
    """Keep the saved budget, Codex config and model catalog in sync."""
    if tokens < 4096:
        raise LaunchError("--context-window must be at least 4096 tokens")
    paths = [root / "codex/config.toml", root / "codex/models.json", root / "backend.json"]
    original = [path.read_text() for path in paths]
    sections = re.split(r"(?m)(?=^\[)", original[0], maxsplit=1)
    pattern = (r"(?m)^(model_context_window[ \t]*=[ \t]*)"
               + re.escape(str(settings["context_window"])) + r"([ \t]*(?:#.*)?)$")
    sections[0], count = re.subn(pattern, lambda m: m[1] + str(tokens) + m[2], sections[0])
    if count != 1:
        raise LaunchError("The instance's context setting was edited; restore it before updating the budget")
    models = json.loads(original[1])
    matches = [model for model in models["models"] if model["slug"] == settings["model"]]
    if len(matches) != 1 or matches[0].get("context_window") != settings["context_window"]:
        raise LaunchError("The model catalog's context setting does not match the saved instance")
    if tokens == settings["context_window"]:
        return settings
    matches[0]["context_window"] = tokens
    updated = dict(settings, context_window=tokens)
    desired = ["".join(sections), json.dumps(models, indent=2) + "\n",
               json.dumps(updated, indent=2) + "\n"]
    backup = Path(tempfile.mkdtemp(prefix="before-context-update-", dir=root))
    for path, content in zip(paths, original):
        private_write(backup / path.relative_to(root), content)
    try:
        for path, content in zip(paths, desired):
            private_write(path, content)
    except OSError:
        for path, content in zip(paths, original):
            private_write(path, content)
        raise
    print(f"Updated context budget to {tokens} tokens. Previous files: {backup}")
    print("Restart the custom desktop and use a new task to load the new budget.")
    return updated


def enable_dsx_skill_routing(root: Path) -> None:
    """Opt in without replacing existing instructions or unrelated settings."""
    path = root / "codex/config.toml"
    original = path.read_text()
    assignment = "developer_instructions = " + json.dumps(DSX_SKILL_ROUTING) + "\n"
    top = re.split(r"(?m)(?=^\[)", original, maxsplit=1)[0]
    if assignment in top:
        return
    if re.search(r'(?m)^\s*(?:developer_instructions|"developer_instructions"|\'developer_instructions\')\s*=', top):
        raise LaunchError("Existing developer_instructions are user-managed; merge the DSX routing guidance explicitly")
    backup = Path(tempfile.mkdtemp(prefix="before-skill-routing-", dir=root))
    private_write(backup / "config.toml", original)
    private_write(path, assignment + original)
    print(f"Enabled DSX skill routing. Previous configuration: {backup / 'config.toml'}")
    print("Use a fresh task in the custom desktop to load these instructions.")


def load_dsx_connection(name: str, source: Path | None) -> dict:
    """Reuse the plugin's registry validation; never fetch or copy bearer tokens."""
    try:
        from nico_common import registry_path
        from nico_connections import load, validate
    except ImportError as exc:
        raise LaunchError("DSX connection setup requires the bundled plugin scripts") from exc
    if not re.fullmatch(r"[a-z0-9][a-z0-9_-]{0,63}", name):
        raise LaunchError("Invalid saved DSX connection name")
    try:
        profile = load((source or registry_path()).expanduser())["connections"][name]
        validate(profile)
    except (OSError, ValueError, KeyError, TypeError) as exc:
        raise LaunchError("Cannot load that saved DSX connection; check its name and source registry") from exc
    return profile


def dsx_environment_config(config: str, registry: Path) -> str:
    """Edit a conventional environment table without replacing other settings."""
    assignment = "NICO_CONNECTIONS_FILE = " + json.dumps(str(registry), ensure_ascii=False) + "\n"
    table = re.search(r"(?ms)^\[shell_environment_policy\.set\][ \t]*(?:#[^\n]*)?\n(.*?)(?=^\[|\Z)", config)
    if table:
        body = table[1]
        pattern = r'(?m)^NICO_CONNECTIONS_FILE[ \t]*=[ \t]*"(?:[^"\\\n]|\\.)*"[ \t]*(?:#[^\n]*)?(?:\n|\Z)'
        if re.search(pattern, body):
            body, count = re.subn(pattern, lambda _: assignment, body)
            if count != 1:
                raise LaunchError("Duplicate NICO_CONNECTIONS_FILE settings")
        elif "NICO_CONNECTIONS_FILE" in body:
            raise LaunchError("Merge the existing NICO_CONNECTIONS_FILE setting into a standard environment table")
        else:
            body = assignment + body
        return config[:table.start(1)] + body + config[table.end(1):]
    # Inline, dotted, and quoted tables are valid TOML but need a deliberate merge.
    remaining = config
    parent = re.search(r"(?ms)^\[shell_environment_policy\][ \t]*(?:#[^\n]*)?\n(.*?)(?=^\[|\Z)", config)
    if parent and not re.search(r'(?m)^\s*(?:set|"set"|\'set\')\s*[.=]', parent[1]):
        remaining = config[:parent.start()] + config[parent.end():]
    if re.search(r'(?m)^\s*[^#\n]*shell_environment_policy', remaining):
        raise LaunchError("Merge the existing shell environment policy into a [shell_environment_policy.set] table")
    return config.rstrip() + "\n\n[shell_environment_policy.set]\n" + assignment


def configure_dsx_connection(root: Path, settings: dict, name: str, profile: dict) -> dict:
    """Copy one saved profile into the instance and persist its default selection."""
    from nico_common import locked_file
    from nico_connections import load

    registry = root / "connections.json"
    paths = [registry, root / "codex/config.toml", root / "backend.json"]
    with locked_file(registry):
        original = [path.read_text() if path.exists() else None for path in paths]
        connections = load(registry)
        connections["connections"][name] = profile
        connections["default"] = name
        updated = dict(settings, dsx_connections_file=str(registry))
        desired = [json.dumps(connections, indent=2) + "\n",
                   dsx_environment_config(original[1], registry),
                   json.dumps(updated, indent=2) + "\n"]
        if desired != original:
            backup = Path(tempfile.mkdtemp(prefix="before-dsx-connection-", dir=root))
            for path, content in zip(paths, original):
                if content is not None:
                    private_write(backup / path.relative_to(root), content)
            try:
                for path, content in zip(paths, desired):
                    private_write(path, content)
            except OSError:
                for path, content in zip(paths, original):
                    if content is None:
                        path.unlink(missing_ok=True)
                    else:
                        private_write(path, content)
                raise
            print(f"Saved DSX default: {name}. Previous files: {backup}")
            print("New tasks use the saved connection; existing tasks may retain earlier settings.")
    return updated


def prepare(args: argparse.Namespace) -> tuple[Path, dict]:
    name = args.mode if args.mode == "nemotron" else args.name
    if not re.fullmatch(r"[a-z0-9][a-z0-9_-]{0,63}", name):
        raise LaunchError("Instance name must use 1–64 lowercase letters, digits, hyphens or underscores")
    root = args.state_dir.expanduser().resolve() / name
    settings_path = root / "backend.json"
    if settings_path.exists():
        settings = json.loads(settings_path.read_text())
    else:
        settings = {"env_key": "OPENAI_API_KEY", "key_file": None, "no_auth": False,
                    "context_window": 32768}
        if args.mode == "nemotron":
            settings.update(model=NEMOTRON_MODEL,
                            base_url=NEMOTRON_BASE_URL,
                            display_name=NEMOTRON_NAME,
                            key_file=str(Path.home() / ".bashrc"),
                            context_window=1048576)
    updates = {key: getattr(args, key) for key in
               ("model", "base_url", "display_name", "env_key", "key_file", "no_auth", "context_window")
               if getattr(args, key) is not None}
    if settings_path.exists():
        updates.pop("context_window", None)
    if args.context_window is not None and args.context_window < 4096:
        raise LaunchError("--context-window must be at least 4096 tokens")
    if updates and settings_path.exists():
        raise LaunchError("This instance is already configured; use a new name for another backend. "
                          "Relaunch an existing instance without backend options.")
    settings.update(updates)
    if settings["no_auth"]:
        settings["key_file"] = None
    if not settings.get("model") or not settings.get("base_url"):
        raise LaunchError("A new custom instance requires --model and --base-url")
    settings.setdefault("display_name", settings["model"])
    url = urlsplit(settings["base_url"])
    if (url.scheme not in {"https", "http"} or not url.hostname or url.username or url.password
            or url.query or url.fragment):
        raise LaunchError("Use an HTTP(S) base URL without credentials, query parameters or fragments")
    if url.scheme == "http" and url.hostname not in {"localhost", "127.0.0.1", "::1"}:
        raise LaunchError("Use HTTPS for a remote provider")
    settings["base_url"] = settings["base_url"].rstrip("/")
    if settings["base_url"].endswith(("/chat/completions", "/responses")):
        raise LaunchError("Pass the API base URL (for example https://inference-api.nvidia.com/v1)")
    if not re.fullmatch(r"[A-Za-z_][A-Za-z0-9_]*", settings["env_key"]):
        raise LaunchError("--env-key must be an environment variable name, not a key value")
    if settings["context_window"] < 4096:
        raise LaunchError("--context-window must be at least 4096 tokens")
    if settings["key_file"]:
        settings["key_file"] = str(Path(settings["key_file"]).expanduser().resolve())
        if not Path(settings["key_file"]).is_file():
            raise LaunchError("The credential source file does not exist")
    check_key(settings)
    profile = load_dsx_connection(args.dsx_connection, args.dsx_connections_file) if args.dsx_connection else None
    codex_home = root / "codex"
    for directory in (root, codex_home, root / "app-data"):
        directory.mkdir(parents=True, exist_ok=True, mode=0o700)
    config_path = codex_home / "config.toml"
    if not settings_path.exists():
        if config_path.exists():
            raise LaunchError("Refusing to overwrite an existing unmanaged Codex configuration")
        private_write(codex_home / "models.json", catalog(settings))
        private_write(config_path, configuration(settings, codex_home / "models.json"))
        private_write(settings_path, json.dumps(settings, indent=2) + "\n")
    elif not config_path.is_file() or not (codex_home / "models.json").is_file():
        raise LaunchError("Instance configuration is incomplete; use a new instance name")
    if args.context_window is not None:
        settings = update_context_window(root, settings, args.context_window)
    if args.mode == "nemotron" and args.update_preset:
        settings = update_nemotron(root, settings)
    if args.dsx_skill_routing:
        enable_dsx_skill_routing(root)
    if profile is not None:
        settings = configure_dsx_connection(root, settings, args.dsx_connection, profile)
    if args.dsx_demo or args.dsx_demo_workspace:
        workspace = (args.dsx_demo_workspace or Path(settings.get('dsx_demo_workspace', root / 'demo-workspace'))).expanduser().resolve()
        if settings.get('dsx_demo_workspace') != str(workspace):
            settings = dict(settings, dsx_demo_workspace=str(workspace))
            private_write(settings_path, json.dumps(settings, indent=2) + '\n')
    if settings.get('dsx_demo_workspace'):
        prepare_dsx_demo(codex_home, Path(settings['dsx_demo_workspace']), settings.get('dsx_connections_file'))
    return root, settings


def prepare_dsx_demo(codex_home: Path, workspace: Path, registry=None, executable=None) -> Path:
    """Use the enabled installed plugin, so prepared questions follow its version."""
    executable = executable or shutil.which('codex')
    if not executable:
        raise LaunchError('Codex CLI is required to prepare the installed DSX demo')
    env = {**os.environ, 'CODEX_HOME': str(codex_home)}
    result = subprocess.run([executable, 'plugin', 'list', '--json'], env=env,
                            capture_output=True, text=True, timeout=120)
    if result.returncode:
        raise LaunchError('Cannot list installed plugins for this Codex instance')
    entries = [item for item in json.loads(result.stdout).get('installed', [])
               if item.get('name') == 'dsx-codex-plugin' and item.get('enabled')]
    if len(entries) != 1:
        raise LaunchError('Install and enable exactly one DSX plugin in this Codex instance first')
    entry = entries[0]
    cache = (codex_home / 'plugins/cache' / entry['marketplaceName'] / 'dsx-codex-plugin' / entry['version']).resolve()
    if not cache.is_relative_to(codex_home.resolve() / 'plugins/cache'):
        raise LaunchError('Unexpected installed plugin path')
    command = [sys.executable, str(cache / 'scripts/dsx_demo.py'), '--prepare-workspace', str(workspace)]
    if registry:
        command += ['--connections-file', str(registry)]
    result = subprocess.run(command, env=env, capture_output=True, text=True, timeout=30)
    if result.returncode:
        raise LaunchError('Could not prepare the DSX demo: ' + result.stderr.strip())
    return workspace


def find_app(explicit: str | None) -> Path:
    if explicit:
        path = Path(explicit).expanduser().resolve()
        if path.exists():
            return path
        raise LaunchError(f"Desktop application not found: {path}")
    candidates = (["/Applications/ChatGPT.app", "/Applications/Codex.app"]
                  if sys.platform == "darwin" else
                  ["/usr/lib/chatgpt/ChatGPT", "/opt/Codex/codex", "/opt/codex/codex"])
    for candidate in candidates:
        if Path(candidate).exists():
            return Path(candidate)
    raise LaunchError("Cannot find the desktop app; supply --app /absolute/path/to/app (not the Codex CLI)")


def launch_command(app: Path, root: Path | None, workspace: Path | None = None) -> tuple[list[str], dict]:
    env = os.environ.copy()
    # A normal launch always uses the normal desktop data and ~/.codex, even if
    # this script was invoked from a custom instance's terminal.
    for key in ("CODEX_HOME", "CODEX_ELECTRON_USER_DATA_PATH", "CODEX_PROFILE", "ELECTRON_RUN_AS_NODE",
                "NICO_CONNECTIONS_FILE"):
        env.pop(key, None)
    custom_env = {} if root is None else {
        "CODEX_HOME": str(root / "codex"),
        "CODEX_ELECTRON_USER_DATA_PATH": str(root / "app-data"),
    }
    if root is not None and (root / "backend.json").exists():
        settings = json.loads((root / "backend.json").read_text())
        if settings.get("dsx_connections_file"):
            custom_env["NICO_CONNECTIONS_FILE"] = settings["dsx_connections_file"]
    env.update(custom_env)
    arguments = [] if root is None else [f"--user-data-dir={root / 'app-data'}"]
    if workspace:
        # Electron's second-instance forwarding can separate a flag from its value.
        arguments.append(f'--open-project={workspace}')
    if sys.platform == "darwin" and app.suffix == ".app":
        command = ["/usr/bin/open"]
        if root is not None:
            command.append("-n")
            for key, value in custom_env.items():
                command.extend(["--env", f"{key}={value}"])
        command.append(str(app))
        if arguments:
            command.extend(["--args", *arguments])
    else:
        command = [str(app), *arguments]
    return command, env


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    modes = parser.add_subparsers(dest="mode", required=True)
    for mode in ("default", "nemotron", "custom"):
        command = modes.add_parser(mode)
        command.add_argument("--app", help="Desktop executable or macOS .app bundle")
        command.add_argument("--prepare-only", action="store_true", help="Prepare configuration without opening a window")
        if mode == "default":
            continue
        if mode == "custom":
            command.add_argument("name", help="Persistent instance name")
        if mode == "nemotron":
            command.add_argument("--update-preset", action="store_true",
                                 help="Back up and upgrade an existing Nemotron preset; restart its desktop afterward")
        command.add_argument("--state-dir", type=Path,
                             default=Path.home() / ".local/share/dsx-codex-plugin/desktop")
        command.add_argument("--base-url", help="Responses-compatible API base URL, usually ending in /v1")
        command.add_argument("--model", help="Exact provider model ID")
        command.add_argument("--display-name", help="Name to show in the model picker")
        auth = command.add_mutually_exclusive_group()
        auth.add_argument("--key-file", help="Bash file defining the credential variable")
        auth.add_argument("--no-auth", action="store_true", default=None)
        command.add_argument("--env-key", help="Credential environment variable name; default OPENAI_API_KEY")
        command.add_argument("--context-window", type=int,
                             help="Set or update the local context budget; custom default 32768, "
                                  "Nemotron default 1048576; restart an existing desktop afterward")
        command.add_argument("--dsx-skill-routing", action="store_true",
                             help="Add DSX skill-loading instructions to this instance, with a backup")
        command.add_argument("--dsx-connection", help="Copy a saved DSX connection into this instance and select it as default")
        command.add_argument("--dsx-connections-file", type=Path,
                             help="Source registry for --dsx-connection; defaults to the plugin's existing registry")
        command.add_argument("--dsx-demo", action="store_true", help="Prepare and open the demo workspace on every launch")
        command.add_argument("--dsx-demo-workspace", type=Path, help="Use this demo workspace instead of the instance default")
    args = parser.parse_args(argv)
    if getattr(args, "dsx_connections_file", None) and not args.dsx_connection:
        parser.error("--dsx-connections-file requires --dsx-connection")
    try:
        app = None if args.prepare_only else find_app(args.app)
        root, settings = (None, None) if args.mode == "default" else prepare(args)
        if root:
            print(f"Custom desktop: {settings['display_name']}\nInstance: {root}\nDirect backend: {settings['base_url']}")
        else:
            print("Normal desktop: existing ~/.codex configuration and default model picker")
        if args.prepare_only:
            return 0
        workspace = Path(settings['dsx_demo_workspace']) if settings and settings.get('dsx_demo_workspace') else None
        command, env = launch_command(app, root, workspace)
        log_path = root / "desktop.log" if root else Path(os.devnull)
        if root and not log_path.exists():
            private_write(log_path, "")
        with log_path.open("ab") as log:
            process = subprocess.Popen(command, env=env, stdin=subprocess.DEVNULL,
                                       stdout=log, stderr=log, start_new_session=True)
        try:
            result = process.wait(timeout=2)
        except subprocess.TimeoutExpired:
            result = 0
        if result:
            raise LaunchError(f"Desktop exited with status {result}; inspect {log_path}")
        print("Launch requested. The normal and custom windows can stay open together.")
        return 0
    except (LaunchError, OSError, ValueError) as exc:
        print(f"Error: {exc}", file=sys.stderr)
        return 1


if __name__ == "__main__":
    raise SystemExit(main())
