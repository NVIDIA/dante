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
VM_MANIFEST=${NICO_LOCAL_VM_MANIFEST:-$STATE_DIR/dante-phases/vm.yaml}
[ -s "$VM_MANIFEST" ] || VM_MANIFEST=$example_dir/vm.yaml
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

blank_targets=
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
    echo "$machine is a stale $guest_arch VM; recreating it as aarch64"
  fi
  blank_targets="$blank_targets $machine"
done

[ -n "$blank_targets" ] || exit 0
: "${NICO_LOCAL_BMC_IMAGE:?export NICO_LOCAL_BMC_IMAGE before recreating blank DPUs}"
: "${NICO_LOCAL_DPU_AGENT_IMAGE:?export NICO_LOCAL_DPU_AGENT_IMAGE before recreating blank DPUs}"

# A process restart is not enough to re-arm every OVMF/iPXE failure mode: the
# target disk and firmware boot state may already have been consumed. Destroy
# only the still-blank members through a scoped stack manifest, then let the
# complete manifest recreate those missing members with fresh blank disks.
reset_manifest=$(mktemp "${TMPDIR:-/tmp}/nico-local-dpu-reset.XXXXXX.yaml")
recreate_manifest=$(mktemp "${TMPDIR:-/tmp}/nico-local-dpu-recreate.XXXXXX.yaml")
trap 'rm -f "$reset_manifest" "$recreate_manifest"' EXIT HUP INT TERM
printf '%s\n' 'name: nico-local' 'vms:' >"$reset_manifest"
for machine in $blank_targets; do
  printf '  %s:\n    image: nico-local/dpu-target\n' "$machine" >>"$reset_manifest"
done

# Materialize complete definitions for only the blank targets. Evaluating the
# full stack here would make a one-DPU PXE retry depend on mutable image tags
# and configuration belonging to every retained VM.
if ! awk -v targets="$blank_targets" '
  BEGIN {
    print "name: nico-local"
    print ""
    print "networks:"
    print "  bmc-admin:"
    print "    mtu: 1500"
    print "  fabric:"
    print "    mtu: 1500"
    count = split(targets, machines, " ")
    for (item_index = 1; item_index <= count; item_index++) {
      if (machines[item_index] == "") {
        continue
      }
      wanted[machines[item_index]] = 1
      number = machines[item_index]
      sub(/^nico-local-dpu-/, "", number)
      # Retain the matching BMC definition so stack up reconciles its
      # power_target to the recreated DPU UUID without touching other groups.
      wanted["nico-local-dpu-bmc-" number] = 1
      print "  host-link-" number ":"
      print "    mtu: 1500"
    }
    print ""
    print "vms:"
  }
  /^[[:space:]]+nico-local-[^:]+:$/ {
    machine = $0
    sub(/^[[:space:]]+/, "", machine)
    sub(/:$/, "", machine)
    emit = machine in wanted
    if (emit) {
      found[machine] = 1
    }
  }
  emit { print }
  END {
    missing = 0
    for (machine in wanted) {
      if (!(machine in found)) {
        print "requested DPU definition missing from VM manifest: " machine > "/dev/stderr"
        missing = 1
      }
    }
    if (missing) {
      exit 1
    }
  }
' "$VM_MANIFEST" >"$recreate_manifest"; then
  echo "failed to select every requested DPU from $VM_MANIFEST" >&2
  exit 1
fi

"$VM_BIN" --state-dir "$STATE_DIR" stack validate -f "$VM_MANIFEST"
"$VM_BIN" --state-dir "$STATE_DIR" stack validate -f "$recreate_manifest"
"$VM_BIN" --state-dir "$STATE_DIR" stack down --force -f "$reset_manifest"
"$VM_BIN" --state-dir "$STATE_DIR" stack up -f "$recreate_manifest"
for machine in $blank_targets; do
  echo "$machine recreated with a fresh disk for its one-shot NICo PXE boot"
done
