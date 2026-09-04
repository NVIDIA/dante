#!/bin/sh
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

set -eu

example_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
repo_root=$(CDPATH= cd -- "$example_dir/../.." && pwd)
VM_BIN=${VM_BIN:-$repo_root/build/bin/vm}
STATE_DIR=${VM_STATE_DIR:-$repo_root/.state}
MACHINE_COUNT=${NICO_LOCAL_MACHINE_COUNT:-$(cat "$STATE_DIR/dante-phases/machine-count" 2>/dev/null || printf '3')}

sudo_cmd() {
  if [ -n "${SUDO_PASSWORD:-}" ]; then
    printf '%s\n' "$SUDO_PASSWORD" | sudo -S -p '' -- "$@"
  else
    sudo -n -- "$@"
  fi
}

unexport_network() {
  network=$1
  bridge=$2
  if ! result=$("$VM_BIN" --state-dir "$STATE_DIR" network inspect --format json "$network" 2>/dev/null); then
    if ip link show "$bridge" >/dev/null 2>&1; then
      sudo_cmd ip link delete dev "$bridge" type bridge
    fi
    return 0
  fi
  host_interface=$(printf '%s' "$result" | jq -r '.host_interface // empty')
  if [ -n "$host_interface" ]; then
    if ip link show "$host_interface" >/dev/null 2>&1; then
      sudo_cmd ip link set dev "$host_interface" nomaster
    fi
    sudo_cmd "$VM_BIN" --state-dir "$STATE_DIR" network unexport "$network" >/dev/null
  fi
  if ip link show "$bridge" >/dev/null 2>&1; then
    sudo_cmd ip link delete dev "$bridge" type bridge
  fi
}

unexport_network bmc-admin nico-vm-admin
unexport_network fabric nico-vm-fabric
number=1
while [ "$number" -le "$MACHINE_COUNT" ]; do
  unexport_network "host-link-$number" "nico-vm-host-$number"
  number=$((number + 1))
done
echo "withdrew $((MACHINE_COUNT + 2)) VM network exports"
