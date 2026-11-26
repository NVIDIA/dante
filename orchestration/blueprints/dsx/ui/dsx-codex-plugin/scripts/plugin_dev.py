#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Validate, reinstall, and verify this checkout's local Codex plugin bundle."""

from __future__ import annotations

import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import time


class DevError(Exception):
    """An actionable development workflow failure."""


def run(command: list[str], cwd: Path) -> str:
    try:
        result = subprocess.run(
            command, cwd=cwd, text=True, capture_output=True, timeout=120,
        )
    except (OSError, subprocess.TimeoutExpired) as error:
        raise DevError(f"Could not run {command[0]}: {error}") from error
    if result.returncode:
        detail = (result.stderr or result.stdout).strip()
        raise DevError(f"{' '.join(command)} failed ({result.returncode}): {detail}")
    return result.stdout.strip()


def read_object(path: Path) -> dict:
    value = json.loads(path.read_text(encoding="utf-8"))
    if not isinstance(value, dict):
        raise DevError(f"Expected a JSON object in {path}")
    return value


def skill_names(root: Path) -> list[str]:
    names = []
    for path in sorted((root / "skills").rglob("SKILL.md")):
        text = path.read_text(encoding="utf-8")
        frontmatter = re.match(r"\A---\r?\n(.*?)\r?\n---(?:\r?\n|$)", text, re.S)
        match = frontmatter and re.search(
            r"^name:\s*([a-z0-9-]+|'[a-z0-9-]+'|\"[a-z0-9-]+\")\s*(?:#.*)?$",
            frontmatter.group(1), re.M,
        )
        if not match:
            raise DevError(f"Expected a simple skill name in {path}")
        name = match.group(1).strip("'\"")
        if name != path.parent.name:
            raise DevError(f"Skill name {name!r} does not match directory {path.parent.name!r}")
        if name in names:
            raise DevError(f"Duplicate skill name: {name}")
        names.append(name)
    return names


def file_hashes(root: Path) -> dict[str, str]:
    hashes = {}
    for directory, subdirs, files in os.walk(root):
        subdirs[:] = sorted(d for d in subdirs if d not in {".git", "__pycache__"})
        for name in subdirs:
            path = Path(directory) / name
            if path.is_symlink():
                raise DevError(f"Cannot verify directory symlink: {path}; use real plugin directories")
        for name in sorted(files):
            if name == ".git" or name.endswith(".pyc"):
                continue
            path = Path(directory) / name
            digest = hashlib.sha256()
            with path.open("rb") as stream:
                for chunk in iter(lambda: stream.read(1024 * 1024), b""):
                    digest.update(chunk)
            hashes[str(path.relative_to(root))] = digest.hexdigest()
    return hashes


class PluginDev:
    def __init__(self, root: Path, args: argparse.Namespace):
        self.root = root.resolve()
        self.args = args
        self.codex_home = args.codex_home.expanduser().resolve()
        system_skills = self.codex_home / "skills" / ".system"
        self.plugin_creator = args.plugin_creator_root or system_skills / "plugin-creator"
        self.skill_creator = args.skill_creator_root or system_skills / "skill-creator"
        self.manifest_path = self.root / ".codex-plugin" / "plugin.json"

    def helper(self, root: Path, name: str, *arguments: str) -> str:
        script = root.expanduser().resolve() / "scripts" / name
        if not script.is_file():
            raise DevError(f"Missing official helper: {script}; set the corresponding --*-creator-root")
        return run([sys.executable, str(script), *arguments], self.root)

    def identifiers(self) -> None:
        manifest = read_object(self.manifest_path)
        self.name = manifest.get("name", "")
        if not isinstance(self.name, str) or not re.fullmatch(r"[A-Za-z0-9_-]+(?:\.[A-Za-z0-9_-]+)*", self.name):
            raise DevError("Invalid plugin name in .codex-plugin/plugin.json")
        arguments = []
        if self.args.marketplace_path:
            arguments = ["--marketplace-path", str(self.args.marketplace_path.expanduser().resolve())]
        self.marketplace = self.helper(self.plugin_creator, "read_marketplace_name.py", *arguments)
        if not re.fullmatch(r"[A-Za-z0-9_-]+", self.marketplace):
            raise DevError("Marketplace helper returned an invalid marketplace name")
        self.selector = f"{self.name}@{self.marketplace}"

    def catalog_entry(self, *, installed: bool = False) -> dict:
        output = run([
            self.args.codex, "plugin", "list", "--marketplace", self.marketplace,
            "--available", "--json",
        ], self.root)
        catalog = json.loads(output)
        if not isinstance(catalog, dict):
            raise DevError("Unexpected codex plugin list response; expected installed/available arrays")
        entries = catalog.get("installed", [])
        if not installed:
            entries = entries + catalog.get("available", [])
        matches = [entry for entry in entries if entry.get("name") == self.name
                   and entry.get("marketplaceName") == self.marketplace]
        if len(matches) != 1:
            raise DevError(f"Expected one {'installed ' if installed else ''}entry for {self.selector}; found {len(matches)}")
        return matches[0]

    def confirm_source(self, entry: dict) -> None:
        source = entry.get("source", {})
        path = source.get("path")
        # The CLI resolves marketplace roots; do not resolve relative to marketplace.json.
        if source.get("source") != "local" or not isinstance(path, str) or not Path(path).is_absolute():
            raise DevError(f"{self.selector} must have an absolute local source resolved by the Codex CLI")
        if Path(path).resolve() != self.root:
            raise DevError(f"Marketplace source resolves to {Path(path).resolve()}, not this checkout {self.root}")

    def validate(self) -> None:
        self.helper(self.plugin_creator, "validate_plugin.py", str(self.root))
        for path in sorted((self.root / "skills").rglob("SKILL.md")):
            self.helper(self.skill_creator, "quick_validate.py", str(path.parent))
        names = skill_names(self.root)
        file_hashes(self.root)  # Reject unreadable files and unsupported directory links before mutation.
        print(f"Validated plugin and {len(names)} skills: {', '.join(names)}")

    def bump(self, entry: dict) -> None:
        previous = read_object(self.manifest_path).get("version")
        used_versions = {previous, entry.get("version")}
        # The official default uses seconds. Never reuse an existing cache directory.
        for attempt in range(3):
            self.helper(self.plugin_creator, "update_plugin_cachebuster.py", str(self.root))
            version = read_object(self.manifest_path).get("version")
            cache = self.cache_path(version)
            if version not in used_versions and not cache.exists():
                print(f"Prepared version: {version}")
                return
            if attempt < 2:
                time.sleep(1.05)
        raise DevError("Could not obtain a fresh timestamp cachebuster after three attempts; retry prepare")

    def cache_path(self, version: str) -> Path:
        if not isinstance(version, str) or not version or version in {".", ".."} or "/" in version or "\\" in version:
            raise DevError(f"Invalid installed plugin version: {version!r}")
        return self.codex_home / "plugins" / "cache" / self.marketplace / self.name / version

    def check(self) -> None:
        entry = self.catalog_entry(installed=True)
        self.confirm_source(entry)
        if not entry.get("enabled"):
            raise DevError(f"{self.selector} is installed but disabled")
        version = read_object(self.manifest_path).get("version")
        if entry.get("version") != version:
            raise DevError(f"Installed version {entry.get('version')} differs from source {version}; run reload")
        cache = self.cache_path(version)
        if not (cache / ".codex-plugin" / "plugin.json").is_file():
            raise DevError(f"Installed cache is missing: {cache}")
        source_files, installed_files = file_hashes(self.root), file_hashes(cache)
        missing = sorted(source_files.keys() - installed_files.keys())
        extra = sorted(installed_files.keys() - source_files.keys())
        changed = sorted(path for path in source_files.keys() & installed_files.keys()
                         if source_files[path] != installed_files[path])
        if missing or extra or changed:
            details = [f"{label}: {', '.join(paths[:8])}" for label, paths in
                       (("missing", missing), ("extra", extra), ("changed", changed)) if paths]
            raise DevError("Installed bundle differs from checkout (" + "; ".join(details) + "); run reload")
        names = skill_names(cache)
        print(f"Verified {self.selector} {version}: {len(source_files)} files match, including skill renames/deletions.")
        print(f"Installed skills: {', '.join(names)}")

    def working_tree(self) -> None:
        status = run(["git", "status", "--short", "--untracked-files=all", "--", "."], self.root)
        if status:
            print(f"Plugin working tree: {len(status.splitlines())} uncommitted paths; reload packages these plugin edits.")
        else:
            print("Plugin working tree is clean.")

    def execute(self) -> None:
        self.identifiers()
        self.working_tree()
        if self.args.command == "check":
            self.check()
        else:
            entry = self.catalog_entry()
            self.confirm_source(entry)
            self.validate()
            if not self.args.no_bump:
                self.bump(entry)
            if self.args.command == "prepare":
                print("Ready to commit the manifest with your plugin changes, then run reload --no-bump.")
                return
            run([self.args.codex, "plugin", "add", self.selector, "--json"], self.root)
            self.check()
        print("Desktop discovery is separate and was not verified by this CLI check.")
        print("In Codex: sidebar Plugins → top-right Manage gear → Ctrl+K → Force reload skills.")
        print("Then start a new Codex task to test behavior.")


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("command", choices=("prepare", "reload", "check"))
    parser.add_argument("--no-bump", action="store_true", help="Reload a version already prepared and committed")
    parser.add_argument("--marketplace-path", type=Path, help="Default: ~/.agents/plugins/marketplace.json")
    parser.set_defaults(codex_home=Path(os.environ.get("CODEX_HOME", "~/.codex")))
    parser.add_argument("--plugin-creator-root", type=Path, help="Override the installed plugin-creator skill directory")
    parser.add_argument("--skill-creator-root", type=Path, help="Override the installed skill-creator directory")
    parser.add_argument("--codex", default="codex", help="Codex CLI executable")
    args = parser.parse_args(argv)
    if args.no_bump and args.command != "reload":
        parser.error("--no-bump is only valid with reload")
    try:
        PluginDev(Path(__file__).resolve().parents[1], args).execute()
    except (DevError, OSError, ValueError) as error:
        print(f"plugin-dev: {error}", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
