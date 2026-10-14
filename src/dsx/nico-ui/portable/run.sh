#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail
set +x

bundle_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
if [[ "${1:-}" == "--help" ]]; then
  printf '%s\n' 'Usage: bash run.sh [path/to/demo.env] [--check]' \
    'Defaults to demo.env beside run.sh. Configure all settings in that file.' \
    'See README.md and demo.env.example. Runtime: Bash and Python 3.10+.'
  exit 0
fi
config_file="$bundle_dir/demo.env"
if [[ $# -gt 0 && "$1" != --* ]]; then
  config_file="$1"
  shift
fi
source "$bundle_dir/demo-env.sh"
load_demo_env "$config_file"
exec "${NICO_PYTHON:-python3}" -B "$bundle_dir/server.py" "$@"
