#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Launch an isolated Codex desktop configured for NVIDIA's Inkling model."""

from __future__ import annotations

import argparse
from pathlib import Path

import codex_desktop

MODEL = "nvidia/thinkingmachines/inkling"
DISPLAY_NAME = "Inkling (Thinking Machines via NVIDIA)"
BASE_URL = "https://inference-api.nvidia.com/v1"
INSTANCE_NAME = "inkling"


def desktop_arguments(argv: list[str] | None = None) -> list[str]:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--app", help="Desktop executable or macOS .app bundle")
    parser.add_argument("--prepare-only", action="store_true",
                        help="Prepare configuration without opening a window")
    parser.add_argument("--state-dir", type=Path,
                        default=Path.home() / ".local/share/dsx-codex-plugin/desktop")
    auth = parser.add_mutually_exclusive_group()
    auth.add_argument("--key-file", help="Bash file defining the credential variable")
    auth.add_argument("--no-auth", action="store_true", default=None)
    parser.add_argument("--env-key", help="Credential environment variable name; default OPENAI_API_KEY")
    parser.add_argument("--context-window", type=int,
                        help="Local context budget; default 32768")
    args = parser.parse_args(argv)

    command = ["custom", INSTANCE_NAME, "--state-dir", str(args.state_dir)]
    if args.app:
        command.extend(["--app", args.app])
    if args.prepare_only:
        command.append("--prepare-only")

    settings_path = args.state_dir.expanduser().resolve() / INSTANCE_NAME / "backend.json"
    if not settings_path.exists():
        command.extend([
            "--base-url", BASE_URL,
            "--model", MODEL,
            "--display-name", DISPLAY_NAME,
        ])
        if args.key_file:
            command.extend(["--key-file", args.key_file])
        elif args.no_auth:
            command.append("--no-auth")
        else:
            command.extend(["--key-file", str(Path.home() / ".bashrc")])
        if args.env_key:
            command.extend(["--env-key", args.env_key])
        if args.context_window is not None:
            command.extend(["--context-window", str(args.context_window)])
    elif any((args.key_file, args.no_auth, args.env_key, args.context_window is not None)):
        parser.error("this Inkling instance is already configured; backend options require a new state directory")
    return command


def main(argv: list[str] | None = None) -> int:
    return codex_desktop.main(desktop_arguments(argv))


if __name__ == "__main__":
    raise SystemExit(main())
