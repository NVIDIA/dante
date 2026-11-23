#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail
working=${DANTE_DPF_WORKING_DIRECTORY:?}
runtime=$working/dpf/runtime
[[ ! -L $working/dpf && ! -L $runtime ]] || { echo 'DPF ownership paths must not be symlinks' >&2; exit 1; }
[[ -f $runtime/.dante-owned && $(<"$runtime/.dante-owned") == "$runtime" ]] || { echo 'DPF runtime ownership mismatch' >&2; exit 1; }
exec 9>"$working/dpf/lifecycle.lock"
flock -n 9 || { echo 'another DPF lifecycle operation is running' >&2; exit 1; }
source "$runtime/environment"
[[ ! -f $runtime/destroyed ]] || { echo 'DPF runtime was destroyed' >&2; exit 1; }
# Core intentionally powers hosts down while onboarding. Only check the full
# running stack after the REST machine lifecycle has reached Ready.
python3 "${DANTE_DPF_ASSET_DIRECTORY:?}/dante/verify-vms.py" \
  "$DANTE_DPF_SOURCE/examples/nico-local-dpf/verify.sh" </dev/null
