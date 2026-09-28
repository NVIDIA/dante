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
test -f "$runtime/prepared"
reconcile_api() {
  sudo -n python3 "${DANTE_DPF_ASSET_DIRECTORY:?}/dante/api_endpoint.py" "$runtime" "$KUBECTL_BIN" "$KUBECONFIG"
}
if [[ ${DANTE_DPF_CONTROL_PLANE_ONLY:-false} == true ]]; then
  test -f "$runtime/activated"
  test -f "$runtime/stack-owned"
  reconcile_api
  exit 0
fi
bash "${DANTE_DPF_ASSET_DIRECTORY:?}/dante/networks.sh" verify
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
reconcile_api
# Reconcile the topology count for existing transient units as well as fresh
# deployments. systemd-run does not inherit the caller's exported environment.
unit=$DANTE_DPF_UNIT_PREFIX-compatibility.service
dropin=/run/systemd/system/$unit.d/20-dante-topology.conf
[[ $NICO_LOCAL_HOST_COUNT == 3 ]] || { echo 'unexpected modeled DPF topology size' >&2; exit 1; }
if ! sudo -n test -f "$dropin" || ! sudo -n grep -qx 'Environment=NICO_LOCAL_HOST_COUNT=3' "$dropin"; then
  [[ $(sudo -n systemctl show "$unit" --property=FragmentPath --value) == "/run/systemd/transient/$unit" ]] || {
    echo 'refusing to update an unowned compatibility service' >&2; exit 1;
  }
  sudo -n install -d -m 0755 "/run/systemd/system/$unit.d"
  printf '[Service]\nEnvironment=NICO_LOCAL_HOST_COUNT=3\n' | sudo -n tee "$dropin" >/dev/null
  sudo -n systemctl daemon-reload
  sudo -n systemctl restart "$unit"
fi
"$VM_BIN" --state-dir "$VM_STATE_DIR" stack up -f "$example/vm.yaml"
"$example/start-power-controller.sh"
# Use current lifecycle validation with the recorded image/configuration inputs.
bash "${DANTE_DPF_ASSET_DIRECTORY:?}/dante/setup.sh"
"$example/verify.sh"
touch "$runtime/deployed"
