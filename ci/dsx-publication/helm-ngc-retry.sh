#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail

# The Python helper selects only NGC pull/push/login operations. Other Helm
# commands pass through once, including installs, upgrades and local packaging.
options=(--passthrough)
if [[ ${1:-} == registry && ${2:-} == login ]]; then
  for argument in "$@"; do
    if [[ $argument == --password-stdin ]]; then options+=(--stdin); fi
  done
fi
exec python3 "$(dirname -- "$0")/registry-retry.py" "${options[@]}" "${DSX_REAL_HELM:?}" "$@"
