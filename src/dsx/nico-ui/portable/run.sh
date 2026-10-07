#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail
set +x

bundle_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
if [[ "${1:-}" == "--help" ]]; then
  printf '%s\n' 'Usage: bash run.sh [trusted-environment-file] [--check]' \
    'Required: NICO_REST_URL, NICO_ORGANIZATION, NICO_TOKEN_URL, NICO_CLIENT_ID,' \
    '          NICO_CLIENT_SECRET or NICO_CLIENT_SECRET_FILE.' \
    'See README.md and demo.env.example. Runtime: Bash and Python 3.9+ only.'
  exit 0
fi
if [[ $# -gt 0 && "$1" != --* ]]; then
  # This is an explicitly selected, trusted shell file, not downloaded config.
  set -a
  source "$1"
  set +a
  shift
fi
exec "${NICO_PYTHON:-python3}" -B "$bundle_dir/server.py" "$@"
