#!/bin/sh
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

set -eu

example_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
repo_root=$(CDPATH= cd -- "$example_dir/../.." && pwd)
VM_BIN=${VM_BIN:-$repo_root/build/bin/vm}
STATE_DIR=${VM_STATE_DIR:-$repo_root/.state}
HOST_NUMBERS=${NICO_LOCAL_HOST_NUMBERS:-1 2 3}
BMC_USERNAME=${NICO_LOCAL_BMC_USERNAME:-root}
BMC_PASSWORD=${NICO_LOCAL_BMC_PASSWORD:-nico-local-rotated}

case "$(uname -m)" in
  aarch64|arm64)
    VM_BIN="$VM_BIN" VM_STATE_DIR="$STATE_DIR" NICO_LOCAL_HOST_NUMBERS="$HOST_NUMBERS" \
      sh "$example_dir/configure-admin-fabric.sh"
    ;;
esac

for number in $HOST_NUMBERS; do
  case "$number" in
    *[!0-9]*|'') echo "NICO_LOCAL_HOST_NUMBERS accepts only positive machine numbers" >&2; exit 2 ;;
  esac
  machine="nico-local-host-$number"
  bmc="nico-local-host-bmc-$number"
  # The host BMC's system ID depends on its hardware profile (Dell:
  # System.Embedded.1, HPE: 1), so read it from the Systems collection.
  system=$("$VM_BIN" --state-dir "$STATE_DIR" shell "$bmc" -- \
    curl --fail --silent --show-error --insecure \
      --user "$BMC_USERNAME:$BMC_PASSWORD" \
      'https://127.0.0.1:8443/redfish/v1/Systems' |
    jq --exit-status --raw-output \
      'if (.Members | length) == 1 then .Members[0]["@odata.id"] else error("expected exactly one host system") end')
  case "$system" in
    /redfish/v1/Systems/*) ;;
    *) echo "$bmc reported an unexpected host system: $system" >&2; exit 1 ;;
  esac
  for override in \
    '{"Boot":{"BootSourceOverrideEnabled":"Disabled","BootSourceOverrideTarget":"None"}}' \
    '{"Boot":{"BootSourceOverrideEnabled":"Once","BootSourceOverrideTarget":"Pxe"}}'; do
    "$VM_BIN" --state-dir "$STATE_DIR" shell "$bmc" -- \
      curl --fail --silent --show-error --insecure \
        --user "$BMC_USERNAME:$BMC_PASSWORD" \
        --header 'Content-Type: application/json' \
        --request PATCH \
        --data "$override" \
        "https://127.0.0.1:8443$system" >/dev/null
  done
  case " ${NICO_LOCAL_PRESERVE_POWER_HOST_NUMBERS:-} " in
    *" $number "*)
      echo "$machine PXE prepared; NICo owns its power cycle"
      continue
      ;;
  esac
  power_state=$("$VM_BIN" --state-dir "$STATE_DIR" shell "$bmc" -- \
    curl --fail --silent --show-error --insecure \
      --user "$BMC_USERNAME:$BMC_PASSWORD" \
      "https://127.0.0.1:8443$system" | jq --raw-output '.PowerState')
  if [ "$power_state" = Off ]; then
    reset_type=On
  else
    reset_type=ForceRestart
  fi
  "$VM_BIN" --state-dir "$STATE_DIR" shell "$bmc" -- \
    curl --fail --silent --show-error --insecure \
      --user "$BMC_USERNAME:$BMC_PASSWORD" \
      --header 'Content-Type: application/json' \
      --request POST \
      --data "{\"ResetType\":\"$reset_type\"}" \
      "https://127.0.0.1:8443$system/Actions/ComputerSystem.Reset" >/dev/null
  echo "$machine started for NICo PXE through its Redfish BMC"
done
