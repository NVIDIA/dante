#!/bin/sh
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

set -u

example_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
repo_root=$(CDPATH= cd -- "$example_dir/../.." && pwd)
VM_BIN=${VM_BIN:-$repo_root/build/bin/vm}
STATE_DIR=${VM_STATE_DIR:-$repo_root/.state}
VM_MANIFEST=${NICO_LOCAL_VM_MANIFEST:-$STATE_DIR/dante-phases/vm.yaml}
[ -s "$VM_MANIFEST" ] || VM_MANIFEST=$example_dir/vm.yaml
phase_dir=${NICO_VM_PHASE_DIR:-$STATE_DIR/dante-phases}
snapshot_dir=${NICO_VM_SNAPSHOT_DIR:-$phase_dir/nico-attachment-snapshot}
cleanup_failed=0

case "$snapshot_dir" in
  /*/nico-attachment-snapshot) ;;
  *) echo "refusing unsafe NICo attachment snapshot directory: $snapshot_dir" >&2; exit 1 ;;
esac

if ! "$example_dir/stop-dpu-builds.sh"; then
  echo "warning: failed to stop DANTE-owned DPU image builds; continuing cleanup" >&2
  cleanup_failed=1
fi
if ! "$example_dir/stop-power-controller.sh"; then
  echo "warning: failed to stop the legacy NICo VM power controller; continuing cleanup" >&2
  cleanup_failed=1
fi
if [ -d "$snapshot_dir" ] && [ ! -f "$snapshot_dir/.complete" ]; then
  rm -rf -- "$snapshot_dir"
  echo "discarded an incomplete pre-attachment snapshot; no NICo resources had been changed"
elif [ -f "$snapshot_dir/.complete" ]; then
  if [ -n "${KUBECONFIG:-}" ] && [ -r "$KUBECONFIG" ] && [ -x "${KUBECTL_BIN:-}" ]; then
    if ! VM_BIN="$VM_BIN" VM_STATE_DIR="$STATE_DIR" "$example_dir/detach-nico.sh"; then
      echo "warning: failed to restore NICo Multus attachment state; continuing cleanup" >&2
      cleanup_failed=1
    fi
  else
    echo "warning: kubeconfig or kubectl is unavailable; skipping NICo Multus restoration" >&2
    cleanup_failed=1
  fi
else
  echo "no DANTE NICo attachment snapshot exists; leaving Kubernetes resources unchanged"
fi
if ! VM_BIN="$VM_BIN" VM_STATE_DIR="$STATE_DIR" "$example_dir/unexport-networks.sh"; then
  echo "warning: failed to withdraw one or more VM network exports; continuing cleanup" >&2
  cleanup_failed=1
fi
if [ -x "$VM_BIN" ] && [ -n "${NICO_HARDWARE_VM_MANIFESTS:-}" ]; then
  # Hardware-only mode with its own manifest list: take every stack down,
  # then the shared networks that run.sh created outside role stacks.
  old_ifs=$IFS
  IFS=:
  # shellcheck disable=SC2086
  set -- $NICO_HARDWARE_VM_MANIFESTS
  IFS=$old_ifs
  stacks_down=true
  for manifest in "$@"; do
    if ! "$VM_BIN" --state-dir "$STATE_DIR" stack down --force --remove-orphans -f "$manifest"; then
      echo "warning: failed to destroy the hardware stack $manifest" >&2
      cleanup_failed=1
      stacks_down=false
    fi
  done
  if [ "$#" -gt 1 ] && [ "$stacks_down" = true ]; then
    machine_count=${NICO_LOCAL_MACHINE_COUNT:-$(cat "$phase_dir/machine-count" 2>/dev/null || printf '3')}
    shared_networks="bmc-admin fabric"
    number=1
    while [ "$number" -le "$machine_count" ]; do
      shared_networks="$shared_networks host-link-$number"
      number=$((number + 1))
    done
    for network in $shared_networks; do
      if "$VM_BIN" --state-dir "$STATE_DIR" network inspect "$network" >/dev/null 2>&1 &&
        ! "$VM_BIN" --state-dir "$STATE_DIR" network destroy "$network" >/dev/null; then
        echo "warning: failed to destroy the shared hardware network $network" >&2
        cleanup_failed=1
      fi
    done
  fi
elif [ -x "$VM_BIN" ]; then
  if ! "$VM_BIN" --state-dir "$STATE_DIR" stack down --force --remove-orphans -f "$VM_MANIFEST"; then
    echo "warning: failed to destroy the NICo VM stack" >&2
    cleanup_failed=1
  else
    rm -f "$phase_dir/deploy-complete"
  fi
else
  echo "warning: workspace-local vm binary is unavailable: $VM_BIN" >&2
  cleanup_failed=1
fi

exit "$cleanup_failed"
