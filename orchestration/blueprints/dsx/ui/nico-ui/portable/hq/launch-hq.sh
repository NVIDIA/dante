#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail
set +x
bundle_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
case "${1:-}" in
  ''|--check|--stop-tunnel) ;;
  *) printf '%s\n' 'Usage: bash launch-hq.sh [--check | --stop-tunnel]'; exit 2 ;;
esac
[[ $# -le 1 ]] || exit 2
source "$bundle_dir/demo-env.sh"
load_demo_env "$bundle_dir/hq.env"
# Bind credential-helper paths to this extracted folder. The shared launcher
# then installs/updates the bundle; stopping does not require setup.
if [[ "${1:-}" != '--stop-tunnel' ]]; then
  "${NICO_PYTHON:-python3}" "$bundle_dir/prepare-hq.py"
fi
# The shared launcher owns both tunnels and verifies the installed reader in
# the desktop sandbox on every launch, including launch-codex.sh hq.env.
bash "$bundle_dir/launch-codex.sh" "$bundle_dir/hq.env" "$@"
