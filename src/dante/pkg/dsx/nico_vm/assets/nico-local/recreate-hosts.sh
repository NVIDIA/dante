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
: "${NICO_LOCAL_HOSTS_MANIFEST:?NICO_LOCAL_HOSTS_MANIFEST is required}"
: "${NICO_LOCAL_HOST_NUMBERS:?NICO_LOCAL_HOST_NUMBERS is required}"
: "${NICO_LOCAL_MACHINE_COUNT:?NICO_LOCAL_MACHINE_COUNT is required}"
: "${NICO_LOCAL_FORCE_INJECT:?NICO_LOCAL_FORCE_INJECT is required}"
: "${NICO_VM_ASSET_SHA256:?NICO_VM_ASSET_SHA256 is required}"
phase_dir=${NICO_VM_PHASE_DIR:-$VM_STATE_DIR/dante-phases}
expected_machine_type=${NICO_LOCAL_EXPECT_MACHINE_TYPE:-}
expected_qemu=${NICO_LOCAL_EXPECT_QEMU:-}
expected_cpu=${NICO_LOCAL_EXPECT_CPU:-}
[ -s "$NICO_LOCAL_VM_MANIFEST" ] || { echo "PRECONDITION FAILED: generated NICo VM manifest is missing: $NICO_LOCAL_VM_MANIFEST" >&2; exit 1; }
[ -s "$NICO_LOCAL_HOSTS_MANIFEST" ] || { echo "PRECONDITION FAILED: generated NICo host manifest is missing: $NICO_LOCAL_HOSTS_MANIFEST" >&2; exit 1; }

vm() { "$VM_BIN" --state-dir "$VM_STATE_DIR" "$@"; }

# Every firmware image the manifest names must exist before anything is
# removed (a nested-virt host points at the edk2 image install-vmaas-host-qemu
# installs; stack up would otherwise fail after the hosts are gone).
for firmware in $(sed -n 's/^[[:space:]]*firmware:[[:space:]]*//p' "$NICO_LOCAL_VM_MANIFEST" | sort -u); do
  [ -r "$firmware" ] || { echo "PRECONDITION FAILED: firmware $firmware named by $NICO_LOCAL_VM_MANIFEST is missing (run install-vmaas-host-qemu for the nested-virt edk2 image)" >&2; exit 1; }
done

# find_process <argv0-executable-realpath> <argv1>: prints the PID of the
# first process whose argv[0] resolves to the executable and whose argv[1]
# matches, or nothing.
find_process() {
  wanted_exe=$1; wanted_arg=$2
  for candidate in /proc/[0-9]*; do
    [ -r "$candidate/cmdline" ] || continue
    exe=$(readlink -f "$candidate/exe" 2>/dev/null || true)
    [ "$exe" = "$wanted_exe" ] || continue
    if tr '\0' '\n' <"$candidate/cmdline" 2>/dev/null | awk -v arg="$wanted_arg" 'NR == 2 && $0 == arg { found = 1 } END { exit(found ? 0 : 1) }'; then
      echo "${candidate#/proc/}"; return 0
    fi
  done
  return 1
}

if [ -n "$expected_qemu" ]; then
  expected_qemu_real=$(readlink -f "$expected_qemu") || { echo "PRECONDITION FAILED: expected QEMU $expected_qemu does not exist" >&2; exit 1; }
  [ -x "$expected_qemu_real" ] || { echo "PRECONDITION FAILED: expected QEMU $expected_qemu_real is not executable" >&2; exit 1; }
  # The daemon forks QEMU, so the override must be in the *running* daemon's
  # environment (a drop-in plus daemon-reload alone is not enough).
  daemon_pid=$(find_process "$(readlink -f "$VM_BIN")" daemon) || { echo "PRECONDITION FAILED: no running vm daemon for $VM_BIN" >&2; exit 1; }
  daemon_override=$(tr '\0' '\n' <"/proc/$daemon_pid/environ" | sed -n 's/^VM_QEMU_SYSTEM_AARCH64=//p' | tail -1)
  [ -n "$daemon_override" ] && [ "$(readlink -f "$daemon_override" 2>/dev/null || echo "$daemon_override")" = "$expected_qemu_real" ] || {
    echo "PRECONDITION FAILED: vm daemon (pid $daemon_pid) environment has VM_QEMU_SYSTEM_AARCH64='${daemon_override}', expected $expected_qemu; restart vm-daemon.service after install-vmaas-host-qemu" >&2
    exit 1
  }
  echo "vm daemon pid $daemon_pid runs aarch64 guests on $expected_qemu_real"
fi

for number in $NICO_LOCAL_HOST_NUMBERS; do
  case "$number" in
    *[!0-9]*|'') echo "PRECONDITION FAILED: NICO_LOCAL_HOST_NUMBERS accepts only positive machine numbers: $number" >&2; exit 2 ;;
  esac
  [ "$number" -ge 1 ] && [ "$number" -le "$NICO_LOCAL_MACHINE_COUNT" ] || {
    echo "PRECONDITION FAILED: host number $number is outside 1..$NICO_LOCAL_MACHINE_COUNT" >&2; exit 2; }
  grep -Eq "^[[:space:]]+nico-local-host-$number:" "$NICO_LOCAL_VM_MANIFEST" || {
    echo "PRECONDITION FAILED: nico-local-host-$number is not declared by $NICO_LOCAL_VM_MANIFEST" >&2; exit 1; }
done

for number in $NICO_LOCAL_HOST_NUMBERS; do
  machine="nico-local-host-$number"
  if vm inspect "$machine" >/dev/null 2>&1; then
    echo "$machine will be removed and recreated from the current manifest"
  else
    echo "$machine is absent; it will be created from the current manifest"
  fi
done
# Rebuild the blank-host image when the hosts use it: it is an empty qcow2 whose
# size (blank-host/Image.pkr.hcl) is the hosts' disk, so a size change must be
# built before the hosts are recreated from it. Cheap (no guest boots).
if grep -qE '^[[:space:]]*image: nico-local/blank-host' "$NICO_LOCAL_VM_MANIFEST"; then
  example_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
  echo "rebuilding nico-local/blank-host from $example_dir/blank-host"
  vm build -t nico-local/blank-host "$example_dir/blank-host"
fi
# Stack-owned machines can only be removed through the stack: a manifest that
# lists just the selected hosts scopes `stack down` to them (no
# --remove-orphans, so every other guest is only reported as an orphan and
# the registration survives; an empty networks section removes no network).
vm stack down --force -f "$NICO_LOCAL_HOSTS_MANIFEST"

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
  if [ -n "$expected_qemu" ] && [ "$qemu_exe" != "$expected_qemu_real" ]; then
    echo "POSTCONDITION FAILED: $machine runs on $qemu_exe, expected $expected_qemu_real" >&2; exit 1
  fi
  qemu_cpu=$(tr '\0' '\n' <"/proc/$qemu_pid/cmdline" | awk 'prev == "-cpu" { print; exit } { prev = $0 }')
  if [ -n "$expected_cpu" ] && [ "$qemu_cpu" != "$expected_cpu" ]; then
    echo "POSTCONDITION FAILED: $machine runs -cpu $qemu_cpu, expected $expected_cpu" >&2; exit 1
  fi
  disk_path=$(tr '\0' '\n' <"/proc/$qemu_pid/cmdline" | sed -n 's/^file=\([^,]*\),if=none,id=vm-root-disk.*/\1/p' | head -1)
  qemu_img=$(command -v qemu-img || true); [ -n "$qemu_img" ] || qemu_img="$(dirname "$qemu_exe")/qemu-img"
  disk_size=$( [ -n "$disk_path" ] && "$qemu_img" info -U --output=json "$disk_path" 2>/dev/null | python3 -c 'import json,sys; print(json.load(sys.stdin).get("virtual-size",0)//(1024**3))' 2>/dev/null || echo "?")
  # Only blank hosts (number > FORCE_INJECT) boot the blank-host image; the
  # force-injected hosts run the node image with its own disk size.
  if [ "$number" -gt "$NICO_LOCAL_FORCE_INJECT" ] && [ -n "${NICO_LOCAL_EXPECT_DISK_GIB:-}" ] && [ "${NICO_LOCAL_EXPECT_DISK_GIB}" != "0" ] && [ "$disk_size" != "${NICO_LOCAL_EXPECT_DISK_GIB}" ]; then
    echo "POSTCONDITION FAILED: $machine root disk is ${disk_size}GiB, expected ${NICO_LOCAL_EXPECT_DISK_GIB}GiB (blank-host image not rebuilt?)" >&2; exit 1
  fi
  echo "$machine: pid $qemu_pid, -machine $qemu_machine, -cpu ${qemu_cpu:-?}, disk ${disk_size}GiB, executable $qemu_exe"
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
