#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
# Restarts the API server for a preparation that enabled DPF bootstrap
# authentication and left the restart pending.
set -euo pipefail
export PATH="${HOME}/.local/bin:${HOME}/bin:/usr/local/bin:/snap/bin:${PATH}"
working=${DANTE_DPF_WORKING_DIRECTORY:?}
runtime=$working/dpf/runtime
snapshot=${DANTE_DPF_ASSET_DIRECTORY:?}
[[ ! -L $working/dpf && ! -L $runtime ]] || { echo 'DPF ownership paths must not be symlinks' >&2; exit 1; }
exec 9>"$working/dpf/lifecycle.lock"
flock -n 9 || { echo 'another DPF lifecycle operation is running' >&2; exit 1; }
[[ -f $runtime/.dante-owned && $(<"$runtime/.dante-owned") == "$runtime" && -f $runtime/prepared ]] || {
  echo 'prepare-nico-dpf must prepare this workspace first' >&2; exit 1;
}
sudo -n python3 "$snapshot/dante/bootstrap_auth.py" "$runtime" restart
