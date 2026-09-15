#!/bin/sh
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

set -eu

example_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
repo_root=$(CDPATH= cd -- "$example_dir/../.." && pwd)
VM_BIN=${VM_BIN:-$repo_root/build/bin/vm}
STATE_DIR=${VM_STATE_DIR:-$repo_root/.state}
DISCOVERY_WAIT_SECONDS=${NICO_LOCAL_DISCOVERY_WAIT_SECONDS:-90}
MACHINE_COUNT=${NICO_LOCAL_MACHINE_COUNT:-$(cat "$STATE_DIR/dante-phases/machine-count" 2>/dev/null || printf '3')}
FORCE_INJECT=${NICO_LOCAL_FORCE_INJECT:-$(cat "$STATE_DIR/dante-phases/force-inject-count" 2>/dev/null || printf '0')}
BMC_USERNAME=${NICO_LOCAL_BMC_USERNAME:-root}
BMC_PASSWORD=${NICO_LOCAL_BMC_PASSWORD:-nico-local-rotated}
DPU_NUMBERS=${NICO_LOCAL_DPU_NUMBERS:-}
if [ -z "$DPU_NUMBERS" ]; then
  number=$((FORCE_INJECT + 1))
  while [ "$number" -le "$MACHINE_COUNT" ]; do
    DPU_NUMBERS="$DPU_NUMBERS $number"
    number=$((number + 1))
  done
fi

for number in $DPU_NUMBERS; do
  case "$number" in
    *[!0-9]*|'')
      echo "NICO_LOCAL_DPU_NUMBERS accepts only machine numbers between 1 and $MACHINE_COUNT" >&2
      exit 2
      ;;
    *)
      [ "$number" -ge 1 ] && [ "$number" -le "$MACHINE_COUNT" ] || {
        echo "NICO_LOCAL_DPU_NUMBERS accepts only machine numbers between 1 and $MACHINE_COUNT" >&2
        exit 2
      }
      ;;
  esac
done

if [ "$DISCOVERY_WAIT_SECONDS" -gt 0 ]; then
  echo "waiting ${DISCOVERY_WAIT_SECONDS}s for NICo to discover the newly registered BMCs"
  sleep "$DISCOVERY_WAIT_SECONDS"
fi

for number in $DPU_NUMBERS; do
  machine="nico-local-dpu-$number"
  guest_arch=$(timeout 5 "$VM_BIN" --state-dir "$STATE_DIR" shell "$machine" -- \
    uname -m 2>/dev/null || true)
  if [ "$guest_arch" = "aarch64" ] && \
    timeout 5 "$VM_BIN" --state-dir "$STATE_DIR" shell "$machine" -- \
      test -f /run/vm-behavioral-dpu-ready >/dev/null 2>&1; then
    echo "$machine already has the behavioral DPU OS; leaving it running"
    continue
  fi
  if [ -n "$guest_arch" ] && [ "$guest_arch" != "aarch64" ]; then
    echo "$machine is a stale $guest_arch VM; expected aarch64" >&2
    exit 1
  fi
  bmc="nico-local-dpu-bmc-$number"
  # Explicitly arm a one-shot PXE boot before the reset, exactly as
  # pxe-boot-hosts.sh already does for hosts. NICo's own
  # SetMachineBootOverride sets BootSourceOverrideTarget "UefiHttp" on this
  # BMC, which the lab BMC mock never maps to a QEMU network boot, so
  # without this override a blank dpu-target disk boots straight to a dead
  # UEFI shell and DPU-agent enrollment times out. "Pxe" is the target the
  # mock does map to the VM runtime's one-shot network boot (confirmed
  # live: pending_boot_once_network flips true and the guest network-boots
  # the NICo imager, writing the full DPU OS to the blank disk).
  "$VM_BIN" --state-dir "$STATE_DIR" shell "$bmc" -- \
    curl --fail --silent --show-error --insecure \
      --user "$BMC_USERNAME:$BMC_PASSWORD" \
      --header 'Content-Type: application/json' \
      --request PATCH \
      --data '{"Boot":{"BootSourceOverrideEnabled":"Once","BootSourceOverrideTarget":"Pxe"}}' \
      'https://127.0.0.1:8443/redfish/v1/Systems/Bluefield' >/dev/null
  "$VM_BIN" --state-dir "$STATE_DIR" shell "$bmc" -- \
    curl --fail --silent --show-error --insecure \
      --user "$BMC_USERNAME:$BMC_PASSWORD" \
      --header 'Content-Type: application/json' \
      --request POST \
      --data '{"ResetType":"ForceRestart"}' \
      'https://127.0.0.1:8443/redfish/v1/Systems/Bluefield/Actions/ComputerSystem.Reset' >/dev/null
  echo "$machine started for its one-shot NICo PXE boot through its Redfish BMC"
done
