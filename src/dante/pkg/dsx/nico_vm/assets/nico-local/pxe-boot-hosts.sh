#!/bin/sh
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

set -eu

example_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
repo_root=$(CDPATH= cd -- "$example_dir/../.." && pwd)
VM_BIN=${VM_BIN:-$repo_root/build/bin/vm}
STATE_DIR=${VM_STATE_DIR:-$repo_root/.state}
VM_MANIFEST=${NICO_LOCAL_VM_MANIFEST:-$STATE_DIR/dante-phases/vm.yaml}
HOST_NUMBERS=${NICO_LOCAL_HOST_NUMBERS:-1 2 3}

reset_manifest=$(mktemp "${TMPDIR:-/tmp}/nico-local-host-reset.XXXXXX.yaml")
trap 'rm -f "$reset_manifest"' EXIT HUP INT TERM
printf '%s\n' 'name: nico-local' 'vms:' >"$reset_manifest"
for number in $HOST_NUMBERS; do
  case "$number" in
    *[!0-9]*|'') echo "NICO_LOCAL_HOST_NUMBERS accepts only positive machine numbers" >&2; exit 2 ;;
  esac
  machine="nico-local-host-$number"
  grep -q "^[[:space:]]*$machine:" "$VM_MANIFEST" || {
    echo "requested host definition missing from VM manifest: $machine" >&2
    exit 1
  }
  printf '  %s:\n    image: nico-local/node-arm64\n' "$machine" >>"$reset_manifest"
done

"$VM_BIN" --state-dir "$STATE_DIR" stack validate -f "$VM_MANIFEST"
"$VM_BIN" --state-dir "$STATE_DIR" stack down --force -f "$reset_manifest"
"$VM_BIN" --state-dir "$STATE_DIR" stack up -f "$VM_MANIFEST"
for number in $HOST_NUMBERS; do
  echo "nico-local-host-$number recreated for NICo PXE after DPU enrollment"
done
