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
snapshot=${DANTE_DPF_ASSET_DIRECTORY:?}
[[ ! -e $runtime || -f $runtime/.dante-owned ]] || { echo 'refusing an unowned DPF runtime directory' >&2; exit 1; }
if [[ -f $runtime/destroyed ]]; then
  [[ $(<"$runtime/.dante-owned") == "$runtime" ]] || exit 1
  python3 "$snapshot/dante/configure.py" preserve-cache "$runtime"
  sudo -n rm -rf -- "$runtime"
fi
install -d -m 0700 "$runtime"
printf '%s\n' "$runtime" >"$runtime/.dante-owned"
python3 "$snapshot/dante/configure.py" "$runtime" "$snapshot"
[[ -f $runtime/.dante-owned && $(<"$runtime/.dante-owned") == "$runtime" ]] || { echo 'DPF runtime ownership mismatch' >&2; exit 1; }
source "$runtime/environment"
[[ ! -f $runtime/destroyed ]] || { echo 'prepare-nico-dpf must run again after destruction' >&2; exit 1; }
adapter=$runtime/source/dante
example=$runtime/source/examples/nico-local-dpf
lab=$runtime/source/library/nico/lab
export DANTE_DPF_RUNTIME=$runtime
# The media publisher runs on this host and consumes the workspace binary.
# Guest images retain their separate /usr/local/libexec installation paths.
export NICO_LOCAL_INSTALLER_MEDIA="$runtime/bin/installer-media"
bash "$adapter/preflight.sh"
python3 "$adapter/core_values.py" "$runtime" check
bash "$adapter/networks.sh" prepare
bash "$adapter/build.sh"
python3 "$adapter/core_values.py" "$runtime"
touch "$runtime/prepared"
