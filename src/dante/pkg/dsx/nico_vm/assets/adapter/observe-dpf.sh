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
adapter=${DANTE_DPF_ASSET_DIRECTORY:?}/dante
example=$runtime/source/examples/nico-local-dpf
lab=$runtime/source/library/nico/lab
export DANTE_DPF_RUNTIME=$runtime
test -f "$runtime/deployed"
export NICO_LOCAL_OVS_CNI_IMAGE
NICO_LOCAL_OVS_CNI_IMAGE=$(<"$runtime/cni/cni-cluster.ref")
# The DPU cluster runs two DNS pods, so a DPU without one loses DNS while NICo
# restarts the DPUs that have them. Run one on every DPU, preferred locally.
python3 "$adapter/node_dns.py" </dev/null 9>&- &
node_dns=$!
# A DPU whose shutdown for the DPF reboot outlasts its host's time off powers
# down after the host is back, and nothing starts it again. Start it.
python3 "$adapter/dpu_power.py" </dev/null 9>&- &
dpu_power=$!
# A newly installed DPU configures itself for about two minutes before its
# kubelet starts pulling service images. Start those pulls as soon as it is up.
python3 "$adapter/image_prepull.py" </dev/null 9>&- &
image_prepull=$!
# An HBN pod can restart FRR around a zebra that keeps running without the
# VRF VNI of the new configuration, which leaves its admin hosts unrouted.
# Give such a zebra the VNI its saved configuration declares.
python3 "$adapter/hbn_vni_repair.py" </dev/null 9>&- &
vni_repair=$!
# NICo restarts each host as soon as its own DPU is ready, which can be
# minutes before the last DPU is. Route the admin hosts of each DPU as its HBN
# converges, beside the waits below, so those boots reach PXE. This ends once
# every DPU's hosts are routed.
admin_routes() {
  local output stop=false
  # An attempt reconfigures the ToR gateway. When asked to stop, finish the
  # attempt in progress and start no other: bash runs this trap only once the
  # attempt has returned, so the attempt is never left running by itself.
  trap 'stop=true' TERM
  until output=$(python3 "$adapter/routed-services.py" admin </dev/null 2>&1); do
    echo "Admin routes are not available yet: ${output##*$'\n'}" >&2
    ! $stop || return 1
    sleep "${DANTE_DPF_ADMIN_ROUTE_RETRY_SECONDS:-10}"
    ! $stop || return 1
  done
  printf '%s\n' "$output"
}
admin_routes 9>&- &
admin_routes_pid=$!
# Ask the admin routes to stop and wait for the attempt in progress, so that
# nothing is still changing the ToR gateway when this script returns.
stop_admin_routes() {
  kill "$admin_routes_pid" 2>/dev/null || :
  wait "$admin_routes_pid" 2>/dev/null
}
trap 'kill "$node_dns" "$dpu_power" "$image_prepull" "$vni_repair" 2>/dev/null || :; stop_admin_routes || :' EXIT
bash "$adapter/wait.sh" </dev/null
# A service pod can start with one chain interface missing from OVS, which
# keeps its DPU from ever becoming OperationalReady. Recreate such a pod
# while the steps below wait for the DPUs.
python3 "$adapter/service_chain_repair.py" </dev/null 9>&- &
chain_repair=$!
trap 'kill "$node_dns" "$dpu_power" "$image_prepull" "$vni_repair" "$chain_repair" 2>/dev/null || :; stop_admin_routes || :' EXIT
# Freshly provisioned or rebooted guests now have agents whose resolver
# snapshots can be reconciled before host discovery proceeds.
python3 "$adapter/pxe_artifacts.py" </dev/null
python3 "$adapter/dns.py" </dev/null
# Give the admin routes ten more minutes. They only help the hosts' first
# boots: when HBN never converges the verification below still runs, waits out
# its own longer deadline, and reports why; the routes are placed again after it.
for attempt in $(seq 1 60); do
  kill -0 "$admin_routes_pid" 2>/dev/null || break
  sleep "${DANTE_DPF_ADMIN_ROUTE_RETRY_SECONDS:-10}"
done
stop_admin_routes || echo 'Admin routes were not placed ahead of the verification' >&2
service_tag=$(python3 - "$runtime" <<'PY'
import json,sys
from pathlib import Path
runtime=Path(sys.argv[1])
config=runtime/'deployment-config.json'
if not config.exists(): config=runtime/'config.json'
values=json.loads(config.read_text())
print(values.get('service_image_tag') or values['image_tag'])
PY
)
# The imported verifier uses the old combined image tag. Scope its compatibility
# environment to the service verification; artifact identity remains unchanged.
for attempt in 1 2; do
  verification_log=$(mktemp "$runtime/verify-dpf.XXXXXX")
  set +e
  DANTE_DPF_IMAGE_TAG="$service_tag" NICO_LOCAL_DPU_AGENT_TAG="$service_tag" \
    "$example/verify-dpf.sh" </dev/null 2>&1 | tee "$verification_log"
  statuses=("${PIPESTATUS[@]}")
  set -e
  if [[ ${statuses[1]} != 0 ]]; then
    rm -f "$verification_log"
    exit "${statuses[1]}"
  fi
  if [[ ${statuses[0]} == 0 ]]; then
    rm -f "$verification_log"
    break
  fi
  # DPF may replace a Ready agent while its cached pod IP is being scraped,
  # and NICo may restart a DPU while its guest is being inspected.
  # Rediscover once, retaining the requirement for a fresh counter increase.
  if [[ $attempt == 2 ]] || ! grep -Fqx \
    -e 'External FMDS verification failed: could not scrape the DPU agent metrics endpoint' \
    -e 'vm: vsock endpoint could not be connected' "$verification_log"; then
    rm -f "$verification_log"
    exit "${statuses[0]}"
  fi
  rm -f "$verification_log"
  echo 'A DPU agent or guest changed during verification; waiting for readiness and verifying once more'
  bash "$adapter/wait.sh" </dev/null
done
python3 "$adapter/routed-services.py" admin </dev/null
touch "$runtime/provisioned"
