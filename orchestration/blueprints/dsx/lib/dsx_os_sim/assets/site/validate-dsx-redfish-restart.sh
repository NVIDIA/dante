#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -Eeuo pipefail

[[ $(id -un) == "${DSX_SITE_OPERATOR:-ubuntu}" ]] || { echo "run as the simulator operator (${DSX_SITE_OPERATOR:-ubuntu})" >&2; exit 2; }

readonly vm=${DSX_SITE_OPERATOR_HOME:-$HOME}/vm
readonly guest=dh-host
readonly restart_timeout_seconds=120
readonly readiness_timeout_seconds=900

[[ -x $vm ]] || { echo 'vmctl wrapper is unavailable' >&2; exit 1; }

runtime_generation() {
  timeout --kill-after=2s 30s "$vm" inspect "$guest" | python3 -c \
    'import json, sys; print(json.load(sys.stdin)["runtime"]["generation"])'
}

guest_ready() {
  local output
  if output=$(timeout --kill-after=2s 30s "$vm" shell "$guest" -- \
      test -f /run/vm-nico-local-node-ready 2>&1); then
    return 0
  fi
  if [[ ${1:-} == verbose ]]; then
    printf '%s\n' "$output" | LC_ALL=C tr -cd '\11\12\40-\176' >&2
  fi
  return 1
}

redfish_restart() {
  sudo -n bash <<'ROOT'
set -Eeuo pipefail
readonly credentials=/root/.simulator-creds
[[ -f $credentials && ! -L $credentials ]]
[[ $(stat -c '%U:%G %a' "$credentials") == 'root:root 600' ]]
source "$credentials"
[[ ${SITE_REDFISH_USERNAME:-} == root ]]
[[ ${SITE_REDFISH_PASSWORD:-} =~ ^[0-9A-Fa-f]{64}$ ]]
[[ ${DH_HOST_BMC_IP:-} == 10.45.1.34 ]]
[[ ${DH_HOST_BMC_CA_CERT:-} == /* && -f $DH_HOST_BMC_CA_CERT && ! -L $DH_HOST_BMC_CA_CERT ]]

curl_config=$(mktemp /root/.dsx-redfish-restart.XXXXXX)
trap 'rm -f -- "$curl_config"' EXIT
chmod 0600 "$curl_config"
printf 'user = "%s:%s"\n' "$SITE_REDFISH_USERNAME" "$SITE_REDFISH_PASSWORD" >"$curl_config"
unset SITE_REDFISH_PASSWORD
# Before NICo's ingest rotates it, the DH host BMC still has its factory credential.
code=$(curl --config "$curl_config" --silent --cacert "$DH_HOST_BMC_CA_CERT" --noproxy library-bmc \
  --resolve "library-bmc:443:$DH_HOST_BMC_IP" --output /dev/null --write-out '%{http_code}' \
  https://library-bmc/redfish/v1/Systems)
if [[ $code == 401 ]]; then
  printf 'user = "root:factory_password"\n' >"$curl_config"
fi

curl --config "$curl_config" --silent --show-error \
  --cacert "$DH_HOST_BMC_CA_CERT" \
  --noproxy library-bmc \
  --resolve "library-bmc:443:$DH_HOST_BMC_IP" \
  --header 'Content-Type: application/json' \
  --request POST \
  --data '{"ResetType":"ForceRestart"}' \
  --output /dev/null --write-out '%{http_code}' \
  https://library-bmc/redfish/v1/Systems/1/Actions/ComputerSystem.Reset
ROOT
}

# A blank host behind its DPU (DANTE topology) has no OS to report readiness; its restart is its new runtime.
blank_host=false
[[ $("$vm" inspect "$guest" | python3 -c 'import json, sys; print(json.load(sys.stdin)["image"])') == \
  nico-local/blank-host ]] && blank_host=true
if ! $blank_host; then
  guest_ready verbose || { echo "$guest is not ready before the restart test" >&2; exit 1; }
fi
before=$(runtime_generation)
started=$(date +%s)

status=$(redfish_restart)
[[ $status == 200 ]] || { echo "Redfish restart returned HTTP $status" >&2; exit 1; }

deadline=$((started + restart_timeout_seconds))
after=$before
while (( $(date +%s) < deadline )); do
  after=$(runtime_generation 2>/dev/null || true)
  [[ -n $after && $after != "$before" ]] && break
  sleep 2
done
[[ -n $after && $after != "$before" ]] || {
  echo "$guest runtime did not restart within ${restart_timeout_seconds}s" >&2
  "$vm" ps >&2 || true
  exit 1
}

if $blank_host; then
  echo "PASS Redfish restarted blank host $guest in $(($(date +%s) - started))s"
  exit 0
fi
deadline=$(($(date +%s) + readiness_timeout_seconds))
until guest_ready; do
  if (( $(date +%s) >= deadline )); then
    echo "$guest did not recover readiness within ${readiness_timeout_seconds}s" >&2
    # Without the guest environment: it can hold the guest's SSH host key.
    "$vm" inspect "$guest" | python3 -c 'import json,sys; m = json.load(sys.stdin); m.pop("env", None); print(json.dumps(m, indent=2))' >&2 || true
    exit 1
  fi
  sleep 2
done

elapsed=$(($(date +%s) - started))
echo "PASS Redfish restarted $guest and readiness recovered in ${elapsed}s"
