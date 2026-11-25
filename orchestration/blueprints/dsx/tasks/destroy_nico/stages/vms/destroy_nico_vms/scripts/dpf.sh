#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail
export PATH="${HOME}/.local/bin:${HOME}/bin:/usr/local/bin:/snap/bin:${PATH}"
working=${DANTE_DPF_WORKING_DIRECTORY:?}
runtime=$working/dpf/runtime
[[ ! -L $working/dpf && ! -L $runtime ]] || { echo 'DPF ownership paths must not be symlinks' >&2; exit 1; }
install -d -m 0700 "$working/dpf"
exec 9>"$working/dpf/lifecycle.lock"
flock -n 9 || { echo 'another DPF lifecycle operation is running' >&2; exit 1; }
if [[ ! -e $runtime ]]; then
  echo 'No DPF runtime exists; nothing to destroy'
  exit 0
fi
[[ -f $runtime/.dante-owned && $(<"$runtime/.dante-owned") == "$runtime" ]] || { echo 'DPF runtime ownership mismatch' >&2; exit 1; }
if [[ ! -f $runtime/environment ]]; then
  # A rejected reference/configuration has not reached host preparation.
  [[ ! -f $runtime/prepared && ! -f $runtime/stack-owned ]] || exit 1
  touch "$runtime/destroyed"
  exit 0
fi
source "$runtime/environment"
if [[ -f $runtime/destroyed ]]; then exit 0; fi
adapter=$runtime/source/dante
example=$runtime/source/examples/nico-local-dpf
lab=$runtime/source/library/nico/lab
export DANTE_DPF_RUNTIME=$runtime
adapter=${DANTE_DPF_ASSET_DIRECTORY:?}/dante
bash "$adapter/destroy.sh"
