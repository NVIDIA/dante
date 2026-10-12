#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail
set +x
bundle_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
source "$bundle_dir/demo-env.sh"
load_demo_env "$bundle_dir/hq.env"
"${NICO_PYTHON:-python3}" "$bundle_dir/prepare-hq.py"
bash "$bundle_dir/install-codex-plugin.sh" "$bundle_dir/hq.env"
printf '%s\n' 'Next: bash launch-hq.sh --check, then bash launch-hq.sh.'
