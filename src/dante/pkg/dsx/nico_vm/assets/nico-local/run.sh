#!/bin/sh
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

set -eu

example_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
repo_root=$(CDPATH= cd -- "$example_dir/../.." && pwd)
assets_root=$(CDPATH= cd -- "$repo_root/.." && pwd)
VM_BIN=${VM_BIN:-$repo_root/build/bin/vm}
STATE_DIR=${VM_STATE_DIR:-$repo_root/.state}
KUBECTL_BIN=${KUBECTL_BIN:-/snap/microk8s/current/kubectl}
KUBECONFIG=${KUBECONFIG:-$HOME/.kube/config}
NICO_LOCAL_BMC_TAG=${NICO_LOCAL_BMC_TAG:-nico-local}
NICO_LOCAL_DPU_AGENT_TAG=${NICO_LOCAL_DPU_AGENT_TAG:-nico-local}
NICO_LOCAL_DHCP_SERVER_TAG=${NICO_LOCAL_DHCP_SERVER_TAG:-nico-local}
: "${NICO_HARDWARE_SHIM_BINARY:?DANTE must stage the arm64 nico-hardware-shim binary}"
: "${NICO_FLINT_BINARY:?DANTE must stage the arm64 nico-flint binary}"
: "${NICO_HARDWARE_SHIM_SERVICE:?DANTE must stage the nico-hardware-shim systemd unit}"
export NICO_LOCAL_BMC_TAG
export NICO_LOCAL_BMC_IMAGE=${NICO_LOCAL_BMC_IMAGE:-10.0.2.2:5000/nico/bmc-mock:$NICO_LOCAL_BMC_TAG}
export NICO_LOCAL_DPU_AGENT_IMAGE=${NICO_LOCAL_DPU_AGENT_IMAGE:-10.0.2.2:5000/nico/forge-dpu-agent:$NICO_LOCAL_DPU_AGENT_TAG}
export NICO_LOCAL_DHCP_SERVER_IMAGE=${NICO_LOCAL_DHCP_SERVER_IMAGE:-10.0.2.2:5000/nico/forge-dhcp-server:$NICO_LOCAL_DHCP_SERVER_TAG}
phase_dir=${NICO_VM_PHASE_DIR:-$STATE_DIR/dante-phases}

install -d -m 0755 "$phase_dir"

collect_process_tree() {
  process_id=$1
  [ -r "/proc/$process_id/task/$process_id/children" ] || return 0
  case " $stale_process_ids " in
    *" $process_id "*) return 0 ;;
  esac
  stale_process_ids="$stale_process_ids $process_id"
  for child_id in $(cat "/proc/$process_id/task/$process_id/children"); do
    collect_process_tree "$child_id"
  done
}

stop_stale_dpu_builds() {
  stale_process_ids=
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

  [ -n "$stale_process_ids" ] || return 0
  echo "Stopping stale DANTE-owned DPU Packer process tree:$stale_process_ids" >&2
  for process_id in $stale_process_ids; do
    kill -TERM "$process_id" 2>/dev/null || true
  done
  remaining_process_ids=$stale_process_ids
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
    echo "Force-stopping stale DANTE-owned DPU Packer process $process_id" >&2
    kill -KILL "$process_id" 2>/dev/null || true
  done
}

dpu_image_exists() {
  "$VM_BIN" --state-dir "$STATE_DIR" image list | awk '
    NR > 1 && $2 == "nico-local/dpu-os" && $NF == "yes" { found = 1 }
    END { exit(found ? 0 : 1) }
  '
}

calculate_dpu_input_digest() {
  {
    (
      cd "$example_dir/dpu"
      find . -type f ! -path './output/*' ! -name packer-manifest.json -print |
        LC_ALL=C sort |
        while IFS= read -r input_file; do
          sha256sum "$input_file" | awk '{ print $1 }'
        done
    )
    for input_file in \
      "$PKR_VAR_nico_hardware_shim_binary" \
      "$PKR_VAR_nico_hardware_shim_service" \
      "$PKR_VAR_nico_flint_binary" \
      "$PKR_VAR_nico_forge_root_ca"; do
      sha256sum "$input_file" | awk '{ print $1 }'
    done
  } | sha256sum | awk '{ print $1 }'
}

can_bootstrap_dpu_cache_stamp() {
  tools_root=$(dirname "$assets_root")/tools
  staged_tool_count=$(find "$tools_root" -mindepth 1 -maxdepth 1 -type d 2>/dev/null | wc -l)
  [ "$staged_tool_count" -eq 1 ] || return 1

  for prior_dpu_dir in "$assets_root/"*/examples/nico-local/dpu; do
    [ "$prior_dpu_dir" != "$example_dir/dpu" ] || continue
    [ -f "$prior_dpu_dir/packer-manifest.json" ] || continue
    [ -f "$prior_dpu_dir/output/dpu/dpu.qcow2" ] || continue
    if diff -qr --exclude=output --exclude=packer-manifest.json \
      "$prior_dpu_dir" "$example_dir/dpu" >/dev/null; then
      echo "Reusing DANTE-owned DPU image from identical successful inputs: $prior_dpu_dir" >&2
      return 0
    fi
  done
  return 1
}

materialize_cached_dpu_pxe_input() {
  current_dpu_image="$example_dir/dpu/output/dpu/dpu.qcow2"
  [ -f "$current_dpu_image" ] && return 0

  for prior_dpu_dir in "$assets_root/"*/examples/nico-local/dpu; do
    [ "$prior_dpu_dir" != "$example_dir/dpu" ] || continue
    prior_dpu_image="$prior_dpu_dir/output/dpu/dpu.qcow2"
    [ -f "$prior_dpu_dir/packer-manifest.json" ] || continue
    [ -f "$prior_dpu_image" ] || continue
    if diff -qr --exclude=output --exclude=packer-manifest.json \
      "$prior_dpu_dir" "$example_dir/dpu" >/dev/null; then
      echo "Materializing cached DPU qcow2 for PXE artifacts from: $prior_dpu_image" >&2
      install -d -m 0755 "$(dirname "$current_dpu_image")"
      cp --reflink=auto "$prior_dpu_image" "$current_dpu_image"
      return 0
    fi
  done

  echo "cached NICo DPU image exists, but its matching DANTE-owned qcow2 could not be found" >&2
  return 1
}

[ "$#" -eq 1 ] || {
  echo "usage: $0 /path/to/infra-controller" >&2
  exit 2
}
infra_source=$(CDPATH= cd -- "$1" && pwd)

stop_stale_dpu_builds
"$example_dir/build-arm64-nico.sh" "$infra_source"

export PKR_VAR_nico_hardware_shim_binary="$NICO_HARDWARE_SHIM_BINARY"
export PKR_VAR_nico_hardware_shim_service="$NICO_HARDWARE_SHIM_SERVICE"
export PKR_VAR_nico_flint_binary="$NICO_FLINT_BINARY"
export PKR_VAR_nico_forge_root_ca="$infra_source/dev/certs/forge_developer_local_only_root_cert_pem"
dpu_serial_log="$phase_dir/packer-dpu-serial.log"
export PKR_VAR_nico_dpu_serial_log="$dpu_serial_log"

for binary in \
  "$PKR_VAR_nico_hardware_shim_binary" \
  "$PKR_VAR_nico_flint_binary"; do
  [ -x "$binary" ] || {
    echo "required NICo VM binary is missing or not executable: $binary" >&2
    exit 1
  }
done
[ -f "$PKR_VAR_nico_hardware_shim_service" ] || {
    echo "required NICo VM service unit is missing: $PKR_VAR_nico_hardware_shim_service" >&2
    exit 1
}
[ -f "$PKR_VAR_nico_forge_root_ca" ] || {
  echo "NICo development Forge root CA is missing: $PKR_VAR_nico_forge_root_ca" >&2
  exit 1
}

if [ "${NICO_LOCAL_SKIP_BMC_BUILD:-false}" != true ]; then
  "$example_dir/build-bmc-mock.sh" "$infra_source"
fi

if [ "${NICO_LOCAL_SKIP_DHCP_SERVER_BUILD:-false}" != true ]; then
  NICO_LOCAL_DHCP_SERVER_BUILD_IMAGE="localhost:5000/nico/forge-dhcp-server:$NICO_LOCAL_DHCP_SERVER_TAG" \
    "$example_dir/build-dhcp-server.sh" "$infra_source"
fi

if [ "${NICO_LOCAL_SKIP_DPU_AGENT_BUILD:-false}" != true ]; then
  NICO_LOCAL_DPU_AGENT_BUILD_IMAGE="localhost:5000/nico/forge-dpu-agent:$NICO_LOCAL_DPU_AGENT_TAG" \
    "$example_dir/build-dpu-agent.sh" "$infra_source"
fi

dpu_input_digest=$(calculate_dpu_input_digest)
dpu_cache_stamp="$phase_dir/dpu-os-input.sha256"
dpu_cache_hit=false
if dpu_image_exists; then
  if [ -f "$dpu_cache_stamp" ] && [ "$(cat "$dpu_cache_stamp")" = "$dpu_input_digest" ]; then
    dpu_cache_hit=true
  elif [ ! -e "$dpu_cache_stamp" ] && can_bootstrap_dpu_cache_stamp; then
    printf '%s\n' "$dpu_input_digest" >"$dpu_cache_stamp"
    dpu_cache_hit=true
  fi
fi

if [ "$dpu_cache_hit" = true ]; then
  echo "Reusing NICo DPU image for input digest $dpu_input_digest" >&2
  materialize_cached_dpu_pxe_input
else
  rm -f "$dpu_serial_log"
  if ! "$VM_BIN" --state-dir "$STATE_DIR" build -t nico-local/dpu-os \
    "$example_dir/dpu"; then
    if [ -s "$dpu_serial_log" ]; then
      echo "=== DPU Packer guest serial log (last 400 lines) ===" >&2
      tail -n 400 "$dpu_serial_log" >&2
    else
      echo "DPU Packer guest serial log was not created: $dpu_serial_log" >&2
    fi
    exit 1
  fi
  printf '%s\n' "$dpu_input_digest" >"$dpu_cache_stamp"
fi
"$VM_BIN" --state-dir "$STATE_DIR" stack build -f "$example_dir/vm.yaml"
"$example_dir/build-pxe-artifacts.sh" "$infra_source"
stack_up_log="$phase_dir/stack-up.log"
if "$VM_BIN" --state-dir "$STATE_DIR" stack up --force -f "$example_dir/vm.yaml" >"$stack_up_log" 2>&1; then
  cat "$stack_up_log"
elif grep -q "stack machine configuration changed" "$stack_up_log"; then
  cat "$stack_up_log" >&2
  echo "Recreating the DANTE-owned NICo VM stack after its image configuration changed" >&2
  VM_BIN="$VM_BIN" VM_STATE_DIR="$STATE_DIR" "$example_dir/unexport-networks.sh"
  "$VM_BIN" --state-dir "$STATE_DIR" stack down --force --remove-orphans -f "$example_dir/vm.yaml"
  "$VM_BIN" --state-dir "$STATE_DIR" stack up --force -f "$example_dir/vm.yaml"
else
  cat "$stack_up_log" >&2
  exit 1
fi
VM_BIN="$VM_BIN" VM_STATE_DIR="$STATE_DIR" "$example_dir/export-networks.sh"

KUBECTL_BIN="$KUBECTL_BIN" KUBECONFIG="$KUBECONFIG" "$example_dir/attach-nico.sh"
VM_BIN="$VM_BIN" VM_STATE_DIR="$STATE_DIR" KUBECTL_BIN="$KUBECTL_BIN" KUBECONFIG="$KUBECONFIG" "$example_dir/verify.sh"
