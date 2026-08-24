#!/bin/sh
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

set -u

example_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
repo_root=$(CDPATH= cd -- "$example_dir/../.." && pwd)
VM_BIN=${VM_BIN:-$repo_root/build/bin/vm}
STATE_DIR=${VM_STATE_DIR:-$repo_root/.state}
phase_dir=${NICO_VM_PHASE_DIR:-$STATE_DIR/dante-phases}
snapshot_dir=${NICO_VM_SNAPSHOT_DIR:-$phase_dir/nico-attachment-snapshot}
cleanup_failed=0
multus_cleanup_failed=0

case "$snapshot_dir" in
  /*/nico-attachment-snapshot) ;;
  *) echo "refusing unsafe NICo attachment snapshot directory: $snapshot_dir" >&2; exit 1 ;;
esac

sudo_cmd() {
  if [ -n "${SUDO_PASSWORD:-}" ]; then
    printf '%s\n' "$SUDO_PASSWORD" | sudo -S -p '' -- "$@"
  else
    sudo -n -- "$@"
  fi
}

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
if [ -f "$phase_dir/multus-installed" ]; then
  if sudo_cmd microk8s disable multus; then
    rm -f "$phase_dir/multus-installed"
  else
    echo "warning: failed to disable the DANTE-installed Multus addon; continuing cleanup" >&2
    cleanup_failed=1
    multus_cleanup_failed=1
  fi
fi
if [ -f "$phase_dir/multus-community-installed" ]; then
  if [ "$multus_cleanup_failed" -ne 0 ]; then
    echo "warning: retaining the DANTE-enabled MicroK8s community addon repository so Multus cleanup can be retried" >&2
  elif sudo_cmd microk8s disable community; then
    rm -f "$phase_dir/multus-community-installed"
  else
    echo "warning: failed to remove the DANTE-enabled MicroK8s community addon repository; continuing cleanup" >&2
    cleanup_failed=1
  fi
fi
if [ -x "$VM_BIN" ]; then
  if ! "$VM_BIN" --state-dir "$STATE_DIR" stack down --force --remove-orphans -f "$example_dir/vm.yaml"; then
    echo "warning: failed to destroy the NICo VM stack" >&2
    cleanup_failed=1
  fi
else
  echo "warning: workspace-local vm binary is unavailable: $VM_BIN" >&2
  cleanup_failed=1
fi

exit "$cleanup_failed"
