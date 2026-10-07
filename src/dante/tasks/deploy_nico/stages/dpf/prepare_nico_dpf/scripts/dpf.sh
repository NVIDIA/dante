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
[[ -f $runtime/.dante-owned && $(<"$runtime/.dante-owned") == "$runtime" ]] || { echo 'build-nico-vm-images must prepare this workspace first' >&2; exit 1; }
[[ ! -e $runtime/destroyed ]] || { echo 'rebuild the destroyed VM workspace before deployment' >&2; exit 1; }
python3 "$snapshot/dante/runtime_artifacts.py" check "$runtime"
python3 "$snapshot/dante/bind_deployment.py" "$runtime"
source "$runtime/environment"
[[ ! -f $runtime/destroyed ]] || { echo 'prepare-nico-dpf must run again after destruction' >&2; exit 1; }
adapter=$runtime/source/dante
example=$runtime/source/examples/nico-local-dpf
lab=$runtime/source/library/nico/lab
export DANTE_DPF_RUNTIME=$runtime
# The media publisher runs on this host and consumes the workspace binary.
# Guest images retain their separate /usr/local/libexec installation paths.
export NICO_LOCAL_INSTALLER_MEDIA="$runtime/bin/installer-media"
bash "$snapshot/dante/preflight.sh"
python3 "$snapshot/dante/core_values.py" "$runtime" check
bash "$snapshot/dante/networks.sh" prepare
python3 "$snapshot/dante/core_values.py" "$runtime"
touch "$runtime/prepared"
