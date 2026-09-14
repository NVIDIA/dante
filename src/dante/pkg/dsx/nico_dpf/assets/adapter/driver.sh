#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail
export PATH="${HOME}/.local/bin:${HOME}/bin:/usr/local/bin:/snap/bin:${PATH}"
[[ $# -ge 2 && $# -le 3 ]] || exit 2
phase=$1
working=$2
runtime=$working/dpf/runtime
[[ ! -L $working/dpf && ! -L $runtime ]] || { echo 'DPF ownership paths must not be symlinks' >&2; exit 1; }
install -d -m 0700 "$working/dpf"
exec 9>"$working/dpf/lifecycle.lock"
flock -n 9 || { echo 'another DPF lifecycle operation is running' >&2; exit 1; }
if [[ $phase == prepare ]]; then
  [[ $# == 3 ]] || exit 2
  snapshot=$3
  [[ ! -e $runtime || -f $runtime/.dante-owned ]] || { echo 'refusing an unowned DPF runtime directory' >&2; exit 1; }
  if [[ -f $runtime/destroyed ]]; then
    [[ $(<"$runtime/.dante-owned") == "$runtime" ]] || exit 1
    python3 "$snapshot/dante/configure.py" preserve-cache "$runtime"
    sudo -n rm -rf -- "$runtime"
  fi
  install -d -m 0700 "$runtime"
  printf '%s\n' "$runtime" >"$runtime/.dante-owned"
  python3 "$snapshot/dante/configure.py" "$runtime" "$snapshot"
fi
[[ -f $runtime/.dante-owned && $(<"$runtime/.dante-owned") == "$runtime" ]] || { echo 'DPF runtime ownership mismatch' >&2; exit 1; }
if [[ $phase == destroy && ! -f $runtime/environment ]]; then
  # A rejected reference/configuration has not reached host preparation.
  [[ ! -f $runtime/prepared && ! -f $runtime/stack-owned ]] || exit 1
  touch "$runtime/destroyed"
  exit 0
fi
source "$runtime/environment"
if [[ $phase == destroy && -f $runtime/destroyed ]]; then exit 0; fi
[[ ! -f $runtime/destroyed ]] || { echo 'prepare-nico-dpf must run again after destruction' >&2; exit 1; }
adapter=$runtime/source/dante
example=$runtime/source/examples/nico-local-dpf
lab=$runtime/source/library/nico/lab
export DANTE_DPF_RUNTIME=$runtime
case $phase in
  prepare)
    bash "$adapter/preflight.sh"
    python3 "$adapter/core_values.py" "$runtime" check
    bash "$adapter/networks.sh" prepare
    bash "$adapter/build.sh"
    python3 "$adapter/core_values.py" "$runtime"
    touch "$runtime/prepared"
    ;;
  deploy)
    test -f "$runtime/prepared"
    bash "$adapter/networks.sh" verify
    if [[ ! -f $runtime/stack-owned ]]; then
      existing=$("$VM_BIN" --state-dir "$VM_STATE_DIR" ps --format json)
      python3 - "$example/vm.yaml" "$existing" <<'PY'
import json,sys,yaml
names = set(yaml.safe_load(open(sys.argv[1]))['vms'])
def walk(value):
    if isinstance(value,dict):
        if value.get('name') in names:
            raise SystemExit('refusing an existing unowned VM: '+value['name'])
        for item in value.values(): walk(item)
    elif isinstance(value,list):
        for item in value: walk(item)
walk(json.loads(sys.argv[2]))
PY
      touch "$runtime/stack-owned"
    fi
    if [[ ! -f $runtime/activated ]]; then
      bash "$adapter/activate.sh"
      touch "$runtime/activated"
    fi
    "$VM_BIN" --state-dir "$VM_STATE_DIR" stack up -f "$example/vm.yaml"
    "$example/start-power-controller.sh"
    "$example/verify.sh"
    touch "$runtime/deployed"
    ;;
  provision)
    test -f "$runtime/deployed"
    # PXE artifacts use an emptyDir, so a pod restart removes the published CA.
    "$lab/publish-site-root.sh" --pxe-only
    export NICO_LOCAL_OVS_CNI_IMAGE
    NICO_LOCAL_OVS_CNI_IMAGE=$(<"$runtime/cni/cni-cluster.ref")
    "$lab/configure-static-dpf.sh"
    bash "$adapter/wait-bfb.sh"
    "$example/provision-dpf.sh"
    "$example/verify-dpf.sh"
    "$example/verify.sh"
    touch "$runtime/provisioned"
    ;;
  verify)
    export NICO_LOCAL_OVS_CNI_IMAGE
    NICO_LOCAL_OVS_CNI_IMAGE=$(<"$runtime/cni/cni-cluster.ref")
    "$example/verify-dpf.sh"
    "$example/verify.sh"
    ;;
  destroy)
    adapter=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
    bash "$adapter/destroy.sh"
    ;;
  *) echo "unsupported DPF phase: $phase" >&2; exit 2 ;;
esac
