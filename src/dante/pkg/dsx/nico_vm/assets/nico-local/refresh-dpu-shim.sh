#!/bin/sh
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

set -eu

example_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
repo_root=$(CDPATH= cd -- "$example_dir/../.." && pwd)
VM_BIN=${VM_BIN:-$repo_root/build/bin/vm}
STATE_DIR=${VM_STATE_DIR:-$repo_root/.state}
shim_binary=${NICO_HARDWARE_SHIM_BINARY:?DANTE must stage the arm64 nico-hardware-shim binary}
flint_binary=${NICO_FLINT_BINARY:?DANTE must stage the arm64 nico-flint binary}
[ -x "$shim_binary" ] && [ -x "$flint_binary" ] || {
  echo "NICo DPU boundary binaries are missing" >&2
  echo "shim: $shim_binary" >&2
  echo "flint: $flint_binary" >&2
  exit 1
}

[ "$#" -gt 0 ] || set -- 1 2 3
for number in "$@"; do
  case "$number" in
    1|2|3) ;;
    *) echo "DPU number must be 1, 2, or 3: $number" >&2; exit 1 ;;
  esac
  machine="nico-local-dpu-$number"
  guest_arch=$(
    "$VM_BIN" --state-dir "$STATE_DIR" shell "$machine" -- uname -m
  )
  [ "$guest_arch" = "aarch64" ] || {
    echo "$machine is $guest_arch; refusing to install the aarch64 DPU boundary" >&2
    echo "recreate the DPU from the current nico-local stack before refreshing it" >&2
    exit 1
  }
  tar -cf - \
      -C "$(dirname "$shim_binary")" "$(basename "$shim_binary")" \
      -C "$(dirname "$flint_binary")" "$(basename "$flint_binary")" |
    "$VM_BIN" --state-dir "$STATE_DIR" shell "$machine" -- sudo sh -ceu '
    staged=$(mktemp -d /tmp/nico-dpu-refresh.XXXXXX)
    trap '\''rm -rf "$staged"'\'' 0 HUP INT TERM
    tar -C "$staged" -xf -
    install -m 0755 "$staged/nico-hardware-shim" /usr/local/bin/nico-hardware-shim
    install -m 0755 "$staged/nico-flint" /usr/local/bin/flint
    # The reduced shim persists only its applied VLAN/VNI projection. Remove
    # the obsolete revision-database document; the simultaneously restarted
    # real agent immediately submits its complete current intent again.
    rm -f /var/lib/nico-hardware-shim/state.json
    systemctl daemon-reload
    systemctl restart nico-hardware-shim.service vm-nico-dpu-agent.service
    for attempt in $(seq 1 60); do
      if systemctl is-active --quiet nico-hardware-shim.service &&
         systemctl is-active --quiet vm-nico-dpu-agent.service; then
        exit 0
      fi
      sleep 1
    done
    systemctl status --no-pager nico-hardware-shim.service vm-nico-dpu-agent.service >&2
    exit 1
  '
  echo "refreshed Go DPU boundary in $machine"
done
