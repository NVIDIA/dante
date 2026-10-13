#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail
set +x

bundle_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
if [[ "${1:-}" == "--help" ]]; then
  printf '%s\n' 'Usage: bash launch-codex.sh [path/to/demo.env] [--prepare-only | --check | --stop-tunnel]' \
    'Loads demo.env beside this script by default, installs or updates the bundle, checks access, and opens Codex.' \
    'Configure the Station connection in demo.env once. No separate installer or helper command is needed.' \
    'For native NVCF model routing, set DSX_CODEX_BACKEND=nvcf; see NVCF.md.'
  exit 0
fi
config_file="$bundle_dir/demo.env"
if [[ $# -gt 0 && "$1" != --* ]]; then
  config_file="$1"
  shift
fi
source "$bundle_dir/demo-env.sh"
load_demo_env "$config_file"
exec "${NICO_PYTHON:-python3}" -B "$bundle_dir/install-codex-plugin.py" --launch "$@"
