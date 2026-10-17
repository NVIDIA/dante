#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Render or check the public NemoClaw example using the workspace generator."""

import argparse

from generate_workspace import DEFAULT_AIPERF_PROFILE, PROFILES, REPO_ROOT, render_dante_yaml


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--check", action="store_true")
    args = parser.parse_args()
    profile = dict(PROFILES["spark2"])
    profile.update(target="spark-example", ssh_user="operator", task_user="operator")
    content = render_dante_yaml(profile, "ollama", "nemoclaw", DEFAULT_AIPERF_PROFILE)
    path = REPO_ROOT / "docs/examples/nemoclaw/dante-ollama-nemoclaw.yaml"
    if args.check:
        if not path.exists() or path.read_text() != content:
            parser.exit(1, "NemoClaw example is stale; run generate_examples.py\n")
    else:
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(content)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
