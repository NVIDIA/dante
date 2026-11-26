#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail
runtime=${1:?}
snapshot=${2:?}
[[ ! -L "$runtime" && ! -L "$runtime/.." ]] || exit 1
if [[ -f $runtime/destroyed ]]; then
  [[ -f $runtime/.dante-owned && ! -L $runtime/.dante-owned && $(<"$runtime/.dante-owned") == "$runtime" ]] || exit 1
  python3 "$snapshot/dante/configure.py" preserve-cache "$runtime"
  sudo -n rm -rf -- "$runtime"
fi
