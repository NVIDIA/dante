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
[[ -f $runtime/.dante-owned && $(<"$runtime/.dante-owned") == "$runtime" ]] || { echo 'DPF runtime ownership mismatch' >&2; exit 1; }
source "$runtime/environment"
[[ ! -f $runtime/destroyed ]] || { echo 'prepare-nico-dpf must run again after destruction' >&2; exit 1; }
adapter=$runtime/source/dante
example=$runtime/source/examples/nico-local-dpf
lab=$runtime/source/library/nico/lab
export DANTE_DPF_RUNTIME=$runtime
test -f "$runtime/deployed"
export NICO_LOCAL_OVS_CNI_IMAGE
NICO_LOCAL_OVS_CNI_IMAGE=$(<"$runtime/cni/cni-cluster.ref")
case ${DANTE_DPF_OBSERVATION_PHASE:?} in
  wait)
    bash "$adapter/wait.sh"
    ;;
  verify)
    "$example/verify-dpf.sh"
    "$example/verify.sh"
    touch "$runtime/provisioned"
    ;;
  *) echo 'invalid DPF observation phase' >&2; exit 1 ;;
esac
