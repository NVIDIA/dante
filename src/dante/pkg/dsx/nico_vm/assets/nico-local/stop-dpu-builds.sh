#!/bin/sh
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

set -eu

example_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
repo_root=$(CDPATH= cd -- "$example_dir/../.." && pwd)
assets_root=$(CDPATH= cd -- "$repo_root/.." && pwd)
STATE_DIR=${VM_STATE_DIR:-$repo_root/.state}
phase_dir=${NICO_VM_PHASE_DIR:-$STATE_DIR/dante-phases}
owned_process_ids=

collect_process_tree() {
  process_id=$1
  [ -r "/proc/$process_id/task/$process_id/children" ] || return 0
  case " $owned_process_ids " in
    *" $process_id "*) return 0 ;;
  esac
  owned_process_ids="$owned_process_ids $process_id"
  for child_id in $(cat "/proc/$process_id/task/$process_id/children"); do
    collect_process_tree "$child_id"
  done
}

for proc_dir in /proc/[0-9]*; do
  process_id=${proc_dir#/proc/}
  [ -r "$proc_dir/cmdline" ] || continue
  [ -L "$proc_dir/cwd" ] || continue
  process_cwd=$(readlink "$proc_dir/cwd" 2>/dev/null || true)
  process_cwd=${process_cwd% (deleted)}
  process_command=$(tr '\000' ' ' <"$proc_dir/cmdline" 2>/dev/null || true)
  matched_process=false
  case "$process_cwd" in
    "$assets_root/"*/examples/nico-local/dpu)
      case "$process_command" in
        "packer build -force Image.pkr.hcl "|"/usr/bin/packer build -force Image.pkr.hcl ")
          matched_process=true
          ;;
      esac
      ;;
  esac
  case "$process_command" in
    "/usr/bin/qemu-system-aarch64 -serial file:$phase_dir/packer-dpu-serial.log "*)
      matched_process=true
      ;;
  esac
  [ "$matched_process" = true ] && collect_process_tree "$process_id"
done

[ -n "$owned_process_ids" ] || exit 0
echo "Stopping DANTE-owned DPU Packer process tree:$owned_process_ids" >&2
for process_id in $owned_process_ids; do
  kill -TERM "$process_id" 2>/dev/null || true
done
remaining_process_ids=$owned_process_ids
attempt=0
while [ -n "$remaining_process_ids" ] && [ "$attempt" -lt 10 ]; do
  attempt=$((attempt + 1))
  sleep 1
  next_remaining=
  for process_id in $remaining_process_ids; do
    [ -d "/proc/$process_id" ] && next_remaining="$next_remaining $process_id"
  done
  remaining_process_ids=$next_remaining
done
for process_id in $remaining_process_ids; do
  echo "Force-stopping DANTE-owned DPU Packer process $process_id" >&2
  kill -KILL "$process_id" 2>/dev/null || true
done
