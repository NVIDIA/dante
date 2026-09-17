#!/bin/sh
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
#
# Recreate selected managed-host guests against the current generated stack
# manifest. Used when a host definition changed in a way the vm tool cannot
# apply in place (a recreate-class field such as machine_type), without
# touching DPUs, BMCs, networks, or NICo attachment. The hosts lose their
# disks and re-enter NICo through PXE exactly as on first deploy.
set -eu
: "${VM_BIN:?VM_BIN is required}"
: "${VM_STATE_DIR:?VM_STATE_DIR is required}"
: "${NICO_LOCAL_VM_MANIFEST:?NICO_LOCAL_VM_MANIFEST is required}"
: "${NICO_LOCAL_HOST_NUMBERS:?NICO_LOCAL_HOST_NUMBERS is required}"
: "${NICO_LOCAL_MACHINE_COUNT:?NICO_LOCAL_MACHINE_COUNT is required}"
: "${NICO_LOCAL_FORCE_INJECT:?NICO_LOCAL_FORCE_INJECT is required}"
: "${NICO_VM_ASSET_SHA256:?NICO_VM_ASSET_SHA256 is required}"
phase_dir=${NICO_VM_PHASE_DIR:-$VM_STATE_DIR/dante-phases}
expected_machine_type=${NICO_LOCAL_EXPECT_MACHINE_TYPE:-}
[ -s "$NICO_LOCAL_VM_MANIFEST" ] || { echo "PRECONDITION FAILED: generated NICo VM manifest is missing: $NICO_LOCAL_VM_MANIFEST" >&2; exit 1; }

vm() { "$VM_BIN" --state-dir "$VM_STATE_DIR" "$@"; }

for number in $NICO_LOCAL_HOST_NUMBERS; do
  case "$number" in
    *[!0-9]*|'') echo "PRECONDITION FAILED: NICO_LOCAL_HOST_NUMBERS accepts only positive machine numbers: $number" >&2; exit 2 ;;
  esac
  [ "$number" -ge 1 ] && [ "$number" -le "$NICO_LOCAL_MACHINE_COUNT" ] || {
    echo "PRECONDITION FAILED: host number $number is outside 1..$NICO_LOCAL_MACHINE_COUNT" >&2; exit 2; }
  grep -q "^  nico-local-host-$number:" "$NICO_LOCAL_VM_MANIFEST" || {
    echo "PRECONDITION FAILED: nico-local-host-$number is not declared by $NICO_LOCAL_VM_MANIFEST" >&2; exit 1; }
done

for number in $NICO_LOCAL_HOST_NUMBERS; do
  machine="nico-local-host-$number"
  if vm inspect "$machine" >/dev/null 2>&1; then
    echo "Removing $machine so it is recreated from the current manifest"
    vm rm --force "$machine"
  else
    echo "$machine is absent; it will be created from the current manifest"
  fi
done

# Only the removed hosts differ from the registered stack, so this recreates
# them and leaves every other guest untouched (a drift on any other machine
# makes stack up fail here, which is the intended stop).
vm stack up --force -f "$NICO_LOCAL_VM_MANIFEST"

case "$(uname -m)" in
  aarch64|arm64)
    # Same first-boot sequence as run.sh: blank hosts PXE through their DPU
    # without the config drive the stack attaches at creation.
    for number in $NICO_LOCAL_HOST_NUMBERS; do
      [ "$number" -gt "$NICO_LOCAL_FORCE_INJECT" ] || continue
      machine="nico-local-host-$number"
      vm kill "$machine"
      vm machine detach-config-drive "$machine"
      vm start "$machine"
    done
    ;;
esac

# Postconditions: each host is running, and (when requested) its QEMU carries
# the expected -machine value and is reported with the executable it runs on.
for number in $NICO_LOCAL_HOST_NUMBERS; do
  machine="nico-local-host-$number"
  vm ps | awk -v name="$machine" 'NR > 1 && $2 == name && $0 ~ / Up / { found = 1 } END { exit(found ? 0 : 1) }' || {
    echo "POSTCONDITION FAILED: $machine is not running after recreate:" >&2; vm ps >&2; exit 1; }
  qemu_pid=""
  for candidate in /proc/[0-9]*; do
    [ -r "$candidate/cmdline" ] || continue
    if tr '\0' '\n' <"$candidate/cmdline" 2>/dev/null | awk -v name="$machine" '
        NR == 1 && $0 !~ /qemu-system-/ { exit 1 }
        prev == "-name" && $0 == name { found = 1 }
        { prev = $0 }
        END { exit(found ? 0 : 1) }'; then
      qemu_pid=${candidate#/proc/}
      break
    fi
  done
  [ -n "$qemu_pid" ] || { echo "POSTCONDITION FAILED: no qemu-system process carries -name $machine" >&2; exit 1; }
  qemu_exe=$(readlink -f "/proc/$qemu_pid/exe" 2>/dev/null || echo unknown)
  qemu_machine=$(tr '\0' '\n' <"/proc/$qemu_pid/cmdline" | awk 'prev == "-machine" { print; exit } { prev = $0 }')
  if [ -n "$expected_machine_type" ]; then
    case "$qemu_machine" in
      "$expected_machine_type"|"$expected_machine_type",*) ;;
      *) echo "POSTCONDITION FAILED: $machine runs -machine $qemu_machine, expected $expected_machine_type" >&2; exit 1 ;;
    esac
  fi
  echo "$machine: pid $qemu_pid, -machine $qemu_machine, executable $qemu_exe"
  echo "DANTE_HOST_QEMU_$number=$qemu_exe"
  echo "DANTE_HOST_MACHINE_$number=$qemu_machine"
done

# The deployment now matches the current manifest again: refresh the
# deploy-nico-vms markers so its next run stays a no-op instead of treating
# the digest change as an incomplete deployment (which would tear down and
# rebuild far more than the hosts). Markers are only refreshed when present.
manifest_digest=$(sha256sum "$NICO_LOCAL_VM_MANIFEST" | awk '{ print $1 }')
if [ -f "$phase_dir/deploy-complete" ]; then
  printf '%s\n' "$manifest_digest" >"$phase_dir/deploy-complete"
  echo "deploy-complete marker refreshed for manifest digest $manifest_digest"
fi
if [ -f "$phase_dir/stack-images-input.sha256" ]; then
  printf '%s\n' "$NICO_VM_ASSET_SHA256:$(uname -m):$(sha256sum "$NICO_LOCAL_VM_MANIFEST" "$NICO_LOCAL_VM_MANIFEST" | sha256sum | awk '{ print $1 }')" >"$phase_dir/stack-images-input.sha256"
  echo "stack image cache stamp refreshed for the current manifest"
fi
echo "DANTE_RECREATED_HOSTS=$NICO_LOCAL_HOST_NUMBERS"
