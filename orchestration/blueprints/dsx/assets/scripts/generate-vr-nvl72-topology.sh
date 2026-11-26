#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

set -euo pipefail

if [[ $# -lt 1 || $# -gt 2 ]]; then
  echo "usage: $0 <output-yaml> [rack-count]" >&2
  exit 2
fi

script_dir=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
if [[ -f "$script_dir/../../blueprint.yaml" ]]; then
  repository_root=$(cd "$script_dir/../../../.." && pwd)
  distribution_root=$(python3 "$repository_root/build/assemble.py" dsx)
else
  distribution_root=$(cd "$script_dir/.." && pwd)
fi
output=$1
rack_count=${2:-42}

cd "$distribution_root/src/dante"
env -u GOROOT go run ./pkg/dsx/rms_test/topology/cmd/generate \
  --output "$output" \
  --racks "$rack_count"
