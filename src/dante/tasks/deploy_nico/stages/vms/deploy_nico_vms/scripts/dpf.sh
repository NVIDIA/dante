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
# shellcheck source=/dev/null
source "$runtime/environment"
[[ ! -f $runtime/destroyed ]] || { echo 'prepare-nico-dpf must run again after destruction' >&2; exit 1; }
adapter=$runtime/source/dante
example=$runtime/source/examples/nico-local-dpf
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
python3 "${DANTE_DPF_ASSET_DIRECTORY:?}/dante/runtime_artifacts.py" check "$runtime"
[[ -s $example/deploy-vm.yaml ]] || { echo 'prepared deployment stack missing; run the VM artifact build before deploying' >&2; exit 1; }
python3 "${DANTE_DPF_ASSET_DIRECTORY:?}/dante/deployment_stack.py" check "$example/vm.yaml" "$example/deploy-vm.yaml"
python3 "$DANTE_DPF_ASSET_DIRECTORY/dante/deployment_stack.py" launch "$example/deploy-vm.yaml" "$runtime/launch-vm.yaml" "${DANTE_DPF_HOST_MEMORY_MIB:-0}"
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
# Imported attachment calls this adapter from the prepared source tree.
# Refresh deployment-only readiness logic without rebuilding any artifacts.
install -m 0755 "$DANTE_DPF_ASSET_DIRECTORY/dante/pxe-ready.sh" "$adapter/pxe-ready.sh"
if [[ ! -f $runtime/activated ]]; then
  bash "$adapter/activate.sh"
  touch "$runtime/activated"
fi
reconcile_api
python3 "$DANTE_DPF_ASSET_DIRECTORY/dante/pxe_artifacts.py" </dev/null
python3 "$DANTE_DPF_ASSET_DIRECTORY/dante/dns.py" </dev/null
timers=("${DANTE_DPF_DISCOVERY_RETRY_SECONDS:-0}" "${DANTE_DPF_POWER_DOWN_WAIT_SECONDS:-0}" "${DANTE_DPF_STATE_ITERATION_SECONDS:-0}"
  "${DANTE_DPF_SITE_EXPLORER_INTERVAL_SECONDS:-0}" "${DANTE_DPF_PREINGESTION_INTERVAL_SECONDS:-0}" "${DANTE_DPF_MACHINE_VALIDATION:-true}")
timer_update=
upgrade_stops=()
trap 'kill $timer_update "${upgrade_stops[@]}" 2>/dev/null || true' EXIT
if [[ ${timers[*]} != '0 0 0 0 0 true' ]]; then
  # Changed timers restart the NICo API. Let that run while the guests start;
  # it is awaited before anything below needs the API.
  python3 "$DANTE_DPF_ASSET_DIRECTORY/dante/discovery_retry.py" "$runtime" "${timers[@]}" </dev/null &
  timer_update=$!
fi
# Fail on a timer update that failed, once, at the point the API is needed.
await_timer_update() {
  [[ -n $timer_update ]] || return 0
  local update=$timer_update
  timer_update=
  wait "$update"
}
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
enrolled=$("$KUBECTL_BIN" --kubeconfig "$KUBECONFIG" get dpus -n dpf-operator-system -o json </dev/null)
if [[ $(jq '.items | length' <<<"$enrolled") -gt 0 ]]; then
  # Installation changes disks and boot state. Never restore the blank stack
  # or restart guests after provisioning ownership has passed to NICo/DPF.
  jq -e 'all(.items[]; .spec.dpuDeviceName | test("^device-02-00-00-0[123]-00-01$"))' <<<"$enrolled" >/dev/null || {
    echo 'refusing to resume a stack with unrelated enrolled DPUs' >&2; exit 1;
  }
  echo 'Enrolled DPUs detected; preserving controller-owned guest disks, boot state, and power'
  await_timer_update
else
  # Starting a guest can fail transiently while its network devices are
  # attached. Bringing the stack up again starts only the missing guests.
  for attempt in 1 2 3; do
    if "$VM_BIN" --state-dir "$VM_STATE_DIR" stack up -f "$runtime/launch-vm.yaml" </dev/null; then
      break
    fi
    [[ $attempt != 3 ]] || { echo 'VM stack did not start after 3 attempts' >&2; exit 1; }
    echo "VM stack start failed (attempt $attempt/3); retrying" >&2
    sleep 5
  done
  # Ubuntu's daily package upgrade starts within an hour of boot on a guest
  # whose image is more than a day old, and restarts services while it runs.
  # On a BMC that aborts a DPU installation in progress. Images built before
  # this was masked in their recipe still carry the timers. Each guest is
  # handled in the background while the rest of the stack is prepared.
  stop_daily_upgrade() {
    # A started guest accepts a shell a little after its console is up.
    for attempt in $(seq 1 36); do
      if "$VM_BIN" --state-dir "$VM_STATE_DIR" shell "nico-local-dpf-$1" -- sudo -n systemctl mask --now \
        apt-daily.timer apt-daily-upgrade.timer apt-daily.service apt-daily-upgrade.service </dev/null 2>/dev/null; then
        return 0
      fi
      sleep 5
    done
    echo "could not stop the daily package upgrade on nico-local-dpf-$1" >&2
    return 1
  }
  for guest in tor $(printf 'host-bmc-%s dpu-bmc-%s ' 1 1 2 2 3 3); do
    stop_daily_upgrade "$guest" &
    upgrade_stops+=("$!")
  done
  await_timer_update
  "$example/start-power-controller.sh" </dev/null
  # Remove the initial cloud-init drives before the official BFB boots, so
  # their user-data cannot override DPF's configuration.
  if [[ ! -f $runtime/stock-targets-prepared ]]; then
    VM_BIN="$VM_BIN" bash "$DANTE_DPF_SOURCE/stock/examples/nico-local/rshim/prepare-targets.sh" 1 2 3 </dev/null
    touch "$runtime/stock-targets-prepared"
  fi
  # Use current lifecycle validation with the recorded image/configuration inputs.
  bash "${DANTE_DPF_ASSET_DIRECTORY:?}/dante/setup.sh" </dev/null
  "$example/verify.sh" </dev/null
  # DPU installations start in the next stage, after every guest is handled.
  for upgrade_stop in "${upgrade_stops[@]}"; do
    wait "$upgrade_stop"
  done
  # They have ended, so the exit trap must not signal their process IDs.
  upgrade_stops=()
fi
# A changed timer restarts the NICo API, and a restarted API accepts gRPC a
# little after its pod reports ready. The next stage creates machines through
# it at once, so leave only once it has kept accepting connections.
api_address=$("$KUBECTL_BIN" --kubeconfig "$KUBECONFIG" get service nico-api -n nico-system \
  -o jsonpath='{.spec.clusterIP}:{.spec.ports[0].port}' </dev/null)
accepted=0
for attempt in $(seq 1 "${DANTE_DPF_API_ACCEPT_ATTEMPTS:-90}"); do
  if timeout 2 bash -c 'exec 3<>"/dev/tcp/${1%:*}/${1##*:}"' probe "$api_address" 2>/dev/null; then
    accepted=$((accepted + 1))
    [[ $accepted -lt 3 ]] || break
  else
    accepted=0
  fi
  sleep "${DANTE_DPF_API_ACCEPT_INTERVAL_SECONDS:-2}"
done
[[ $accepted -ge 3 ]] || { echo "NICo API at $api_address does not accept connections" >&2; exit 1; }
# Once enrolled, NICo/DPF may intentionally power down hosts and their links.
# exercise-nico-machine-flow verifies the complete stack after provisioning.
touch "$runtime/deployed"
