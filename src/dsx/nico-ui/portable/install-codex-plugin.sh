#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail
set +x

bundle_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
if [[ "${1:-}" == "--help" ]]; then
  printf '%s\n' 'Usage: bash install-codex-plugin.sh [path/to/demo.env]' \
    'Loads demo.env beside this script by default, then installs the bundled plugin.' \
    'Set CODEX_HOME, DSX_CODEX_BIN and NICO_PYTHON in demo.env if needed.'
  exit 0
fi
config_file="$bundle_dir/demo.env"
if [[ $# -gt 0 && "$1" != --* ]]; then
  config_file="$1"
  shift
fi
source "$bundle_dir/demo-env.sh"
load_demo_env "$config_file"
exec "${NICO_PYTHON:-python3}" -B "$bundle_dir/install-codex-plugin.py" "$@"
