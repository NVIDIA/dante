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
NICO_LOCAL_MODE=${NICO_LOCAL_MODE:-attached}
: "${NICO_BMC_VIRSH_BINARY:?DANTE must stage the amd64 vm-bmc-virsh binary}"
case "$NICO_LOCAL_MODE" in
  attached)
    : "${NICO_HARDWARE_SHIM_BINARY:?DANTE must stage the arm64 nico-hardware-shim binary}"
    : "${NICO_FLINT_BINARY:?DANTE must stage the arm64 nico-flint binary}"
    : "${NICO_HARDWARE_SHIM_SERVICE:?DANTE must stage the nico-hardware-shim systemd unit}"
    ;;
  hardware-only) ;;
  *) echo "NICO_LOCAL_MODE must be attached or hardware-only" >&2; exit 2 ;;
esac
export NICO_LOCAL_BMC_TAG
export NICO_LOCAL_BMC_IMAGE=${NICO_LOCAL_BMC_IMAGE:-10.0.2.2:5000/nico/bmc-mock:$NICO_LOCAL_BMC_TAG}
export NICO_LOCAL_DPU_AGENT_IMAGE=${NICO_LOCAL_DPU_AGENT_IMAGE:-192.168.49.1:5000/nico/forge-dpu-agent:$NICO_LOCAL_DPU_AGENT_TAG}
export NICO_LOCAL_DHCP_SERVER_IMAGE=${NICO_LOCAL_DHCP_SERVER_IMAGE:-192.168.49.1:5000/nico/forge-dhcp-server:$NICO_LOCAL_DHCP_SERVER_TAG}
phase_dir=${NICO_VM_PHASE_DIR:-$STATE_DIR/dante-phases}
MACHINE_COUNT=${NICO_LOCAL_MACHINE_COUNT:-3}
FORCE_INJECT=${NICO_LOCAL_FORCE_INJECT:-0}
VM_MANIFEST=${NICO_LOCAL_VM_MANIFEST:-$example_dir/vm.yaml}
BOOTSTRAP_VM_MANIFEST=${NICO_LOCAL_BOOTSTRAP_VM_MANIFEST:-$VM_MANIFEST}
DEFERRED_VM_MANIFEST=${NICO_LOCAL_DEFERRED_VM_MANIFEST:-$VM_MANIFEST}
# An external hardware image builder publishes its own images and needs no vmctl build cache.
if [ "$NICO_LOCAL_MODE" != hardware-only ] || [ -z "${NICO_HARDWARE_IMAGE_BUILDER:-}" ]; then
  python3 "$repo_root/dante/configure-vm-cache.py" "$repo_root" "$STATE_DIR" legacy
  cd "$repo_root"
fi

case "$(uname -m)" in
  aarch64|arm64)
    node_image=nico-local/node-arm64
    node_build_directory=node-arm64
    if [ "$FORCE_INJECT" -eq 0 ]; then
      node_image=nico-local/blank-host
      node_build_directory=blank-host
    fi
    ;;
  x86_64|amd64)
    node_image=nico-local/node
    node_build_directory=node
    ;;
  *)
    echo "NICo VM hosting requires Linux amd64 or arm64" >&2
    exit 1
    ;;
esac

install -d -m 0755 "$phase_dir"
case "$MACHINE_COUNT:$FORCE_INJECT" in
  *[!0-9:]*|:*|*:) echo "machine count and force injection count must be integers" >&2; exit 2 ;;
esac
[ "$MACHINE_COUNT" -ge 1 ] && [ "$FORCE_INJECT" -le "$MACHINE_COUNT" ] || {
  echo "force injection count must be between 0 and machine count" >&2
  exit 2
}
[ -s "$VM_MANIFEST" ] || { echo "generated NICo VM manifest is missing: $VM_MANIFEST" >&2; exit 1; }
manifest_digest=$(sha256sum "$VM_MANIFEST" | awk '{ print $1 }')
deploy_complete_marker=$phase_dir/deploy-complete
deployment_complete=false
if [ -f "$deploy_complete_marker" ] && [ "$(cat "$deploy_complete_marker")" = "$manifest_digest" ]; then
  deployment_complete=true
else
  rm -f "$deploy_complete_marker"
fi
initial_vm_manifest=$VM_MANIFEST
reset_deferred_vms=false
if [ "$deployment_complete" != true ]; then
  [ -s "$BOOTSTRAP_VM_MANIFEST" ] || {
    echo "generated NICo VM bootstrap manifest is missing: $BOOTSTRAP_VM_MANIFEST" >&2
    exit 1
  }
  [ -s "$DEFERRED_VM_MANIFEST" ] || {
    echo "generated NICo VM deferred manifest is missing: $DEFERRED_VM_MANIFEST" >&2
    exit 1
  }
  initial_vm_manifest=$BOOTSTRAP_VM_MANIFEST
  reset_deferred_vms=true
fi
printf '%s\n' "$MACHINE_COUNT" >"$phase_dir/machine-count"
printf '%s\n' "$FORCE_INJECT" >"$phase_dir/force-inject-count"

materialize_cached_dpu_pxe_input() {
  current_dpu_image="$example_dir/dpu/output/dpu/dpu.qcow2"
  export_directory=$(mktemp -d "$phase_dir/.dpu-export.XXXXXXXX")
  if ! "$VM_BIN" --state-dir "$STATE_DIR" image export --flatten nico-local/dpu-os --output "$export_directory/image.vmi"; then
    rm -rf -- "$export_directory"
    return 1
  fi
  if ! python3 "$repo_root/dante/materialize-disk.py" "$export_directory/image.vmi" "$current_dpu_image"; then
    rm -rf -- "$export_directory"
    return 1
  fi
  rm -rf -- "$export_directory"
}

# Hardware-only mode starts the emulated hardware (hosts, DPUs, their BMCs and
# networks) for an external controller. It builds no NICo binaries, needs no
# infra-controller checkout or Kubernetes, and does not attach anything to NICo.
if [ "$NICO_LOCAL_MODE" = hardware-only ]; then
  [ "$#" -eq 0 ] || {
    echo "usage: NICO_LOCAL_MODE=hardware-only $0" >&2
    exit 2
  }
  hardware_manifests=${NICO_HARDWARE_VM_MANIFESTS:-$VM_MANIFEST}
  old_ifs=$IFS
  IFS=:
  # Split the colon-separated manifest list into positional parameters.
  # shellcheck disable=SC2086
  set -- $hardware_manifests
  IFS=$old_ifs
  [ "$#" -gt 0 ] || {
    echo "no hardware stack manifests were provided" >&2
    exit 1
  }
  for manifest in "$@"; do
    [ -f "$manifest" ] && [ ! -L "$manifest" ] || {
      echo "hardware stack manifest is missing or unsafe: $manifest" >&2
      exit 1
    }
    "$VM_BIN" --state-dir "$STATE_DIR" stack validate -f "$manifest"
  done
  [ -x "$NICO_BMC_VIRSH_BINARY" ] || {
    echo "required NICo VM binary is missing or not executable: $NICO_BMC_VIRSH_BINARY" >&2
    exit 1
  }
  if [ -n "${NICO_HARDWARE_IMAGE_BUILDER:-}" ]; then
    # An external builder publishes the stack images. It reruns only when the
    # manifests or its declared image input change.
    : "${NICO_VM_ASSET_SHA256:?DANTE must provide the embedded NICo VM asset digest}"
    [ -x "$NICO_HARDWARE_IMAGE_BUILDER" ] && [ ! -L "$NICO_HARDWARE_IMAGE_BUILDER" ] || {
      echo "hardware image builder is missing or not executable: $NICO_HARDWARE_IMAGE_BUILDER" >&2
      exit 1
    }
    image_input=${NICO_HARDWARE_IMAGE_INPUT:-}
    [ -n "$image_input" ] && [ -f "$image_input" ] && [ ! -L "$image_input" ] || {
      echo "NICO_HARDWARE_IMAGE_INPUT must name the regular file that identifies the builder's images" >&2
      exit 1
    }
    stack_input_digest="$NICO_VM_ASSET_SHA256:$(uname -m):$(sha256sum "$@" "$image_input" | sha256sum | awk '{ print $1 }')"
    stack_cache_stamp="$phase_dir/hardware-stack-images-input.sha256"
    hardware_node_image=${NICO_LOCAL_NODE_IMAGE:-$node_image}
    # Print the first image that is not present: the node and BMC images,
    # then every image a hardware manifest references. stack up needs all
    # of them, so a missing one must fail before the stamp is written.
    missing_hardware_image() {
      present_images=$("$VM_BIN" --state-dir "$STATE_DIR" image list | awk 'NR > 1 && $NF == "yes" { print $2 }')
      for required_image in "$hardware_node_image" nico-local/bmc $(sed -n "s/^[[:space:]]*image:[[:space:]]*[\"']\{0,1\}\([^\"'[:space:]]*\).*/\1/p" "$@" | sort -u); do
        printf '%s\n' "$present_images" | grep -Fqx -- "$required_image" || {
          printf '%s\n' "$required_image"
          return 0
        }
      done
      return 1
    }
    if missing_hardware_image "$@" >/dev/null || [ ! -f "$stack_cache_stamp" ] || [ "$(cat "$stack_cache_stamp")" != "$stack_input_digest" ]; then
      "$NICO_HARDWARE_IMAGE_BUILDER"
      if missing_image=$(missing_hardware_image "$@"); then
        echo "hardware image builder did not publish $missing_image, which the hardware stacks use" >&2
        exit 1
      fi
      printf '%s\n' "$stack_input_digest" >"$stack_cache_stamp"
    fi
  else
    # DANTE builds the hardware images itself; none of them contains NICo software.
    export PKR_VAR_nico_bmc_virsh_binary="$NICO_BMC_VIRSH_BINARY"
    if [ "${NICO_LOCAL_SKIP_BMC_BUILD:-false}" != true ]; then
      "$example_dir/build-bmc-mock.sh"
    fi
    for manifest in "$@"; do
      "$VM_BIN" --state-dir "$STATE_DIR" stack build -f "$manifest"
    done
  fi
  # A controller in the stack (a second manifest) reaches the lab networks
  # directly; exporting them to host bridges is only for a controller on the
  # host, outside the stacks, so it is opt-in here.
  hardware_export_networks=${NICO_HARDWARE_EXPORT_NETWORKS:-false}
  case "$hardware_export_networks" in
    true | false) ;;
    *) echo "NICO_HARDWARE_EXPORT_NETWORKS must be true or false" >&2; exit 2 ;;
  esac
  # A single manifest declares the lab networks itself, so they exist only
  # after its stack is up; vmctl does not adopt a network created outside the
  # stack. Role stacks share the lab networks, so those are created up front.
  shared_networks_created=false
  if [ "$#" -gt 1 ]; then
    ensure_network() {
      if ! "$VM_BIN" --state-dir "$STATE_DIR" network inspect "$1" >/dev/null 2>&1; then
        "$VM_BIN" --state-dir "$STATE_DIR" network create --mtu "$2" "$1" >/dev/null
      fi
    }
    ensure_network bmc-admin 1500
    ensure_network fabric 1500
    network_number=1
    while [ "$network_number" -le "$MACHINE_COUNT" ]; do
      ensure_network "host-link-$network_number" 1500
      network_number=$((network_number + 1))
    done
    shared_networks_created=true
  fi
  # Export before the pre-up hook only when the networks already exist; the
  # export after the stacks start covers the single-manifest case.
  if [ "$hardware_export_networks" = true ] && [ "$shared_networks_created" = true ]; then
    VM_BIN="$VM_BIN" VM_STATE_DIR="$STATE_DIR" "$example_dir/export-networks.sh"
  fi
  if [ -n "${NICO_HARDWARE_PRE_UP_HOOK:-}" ]; then
    [ -x "$NICO_HARDWARE_PRE_UP_HOOK" ] && [ ! -L "$NICO_HARDWARE_PRE_UP_HOOK" ] || {
      echo "hardware pre-up hook is missing or not executable: $NICO_HARDWARE_PRE_UP_HOOK" >&2
      exit 1
    }
    "$NICO_HARDWARE_PRE_UP_HOOK"
  fi
  # One stack at a time: host VMs starting together can fail QEMU's KVM CPU
  # probe under nested virtualization.
  stack_up_log="$phase_dir/stack-up.log"
  for manifest in "$@"; do
    echo "Starting hardware stack: $manifest"
    if "$VM_BIN" --state-dir "$STATE_DIR" stack up --force -f "$manifest" >"$stack_up_log" 2>&1; then
      cat "$stack_up_log"
    elif grep -q "stack machine configuration changed" "$stack_up_log"; then
      # vmctl does not recreate machines whose image or environment changed,
      # for example a new BMC image, or the standalone BMC settings on a lab
      # first started in attached mode. Recreate this stack, as attached mode
      # does. A single manifest owns the lab networks, so their host exports
      # are withdrawn before it goes down and restored after the stacks
      # start. Role stacks share networks created outside them: those, their
      # exports and anything the pre-up hook attached stay in place.
      cat "$stack_up_log" >&2
      echo "Recreating hardware stack $manifest after its machine configuration changed" >&2
      if [ "$shared_networks_created" = false ]; then
        VM_BIN="$VM_BIN" VM_STATE_DIR="$STATE_DIR" "$example_dir/unexport-networks.sh"
      fi
      "$VM_BIN" --state-dir "$STATE_DIR" stack down --force --remove-orphans -f "$manifest"
      "$VM_BIN" --state-dir "$STATE_DIR" stack up --force -f "$manifest" || {
        echo "hardware stack failed: $manifest" >&2
        exit 1
      }
    else
      cat "$stack_up_log" >&2
      echo "hardware stack failed: $manifest" >&2
      exit 1
    fi
    echo "Hardware stack ready: $manifest"
  done
  if [ "$hardware_export_networks" = true ]; then
    VM_BIN="$VM_BIN" VM_STATE_DIR="$STATE_DIR" "$example_dir/export-networks.sh"
  fi
  echo "Hardware-only mode: host and DPU guests, BMCs and networks are running; NICo and Kubernetes were not modified"
  exit 0
fi

[ "$#" -eq 1 ] || {
  echo "usage: $0 /path/to/infra-controller" >&2
  exit 2
}
infra_source=$(CDPATH= cd -- "$1" && pwd)

"$example_dir/stop-dpu-builds.sh"
"$example_dir/build-arm64-nico.sh" "$infra_source"
"$example_dir/build-dpu-runtime.sh" "$infra_source"

export PKR_VAR_nico_hardware_shim_binary="$NICO_HARDWARE_SHIM_BINARY"
export PKR_VAR_nico_hardware_shim_service="$NICO_HARDWARE_SHIM_SERVICE"
export PKR_VAR_nico_flint_binary="$NICO_FLINT_BINARY"
export PKR_VAR_nico_bmc_virsh_binary="$NICO_BMC_VIRSH_BINARY"
export PKR_VAR_nico_dpu_runtime_dir="$infra_source/target-arm64-local/dpu-runtime"
export PKR_VAR_forge_dpu_agent_binary="$infra_source/target-arm64-local/aarch64-unknown-linux-gnu/release/forge-dpu-agent"
export PKR_VAR_forge_scout_binary="$infra_source/target-arm64-local/aarch64-unknown-linux-gnu/release/forge-scout"
dpu_serial_log="$phase_dir/packer-dpu-serial.log"
export PKR_VAR_nico_dpu_serial_log="$dpu_serial_log"

for binary in \
  "$PKR_VAR_nico_bmc_virsh_binary" \
  "$PKR_VAR_nico_hardware_shim_binary" \
  "$PKR_VAR_nico_flint_binary" \
  "$PKR_VAR_forge_dpu_agent_binary" \
      "$PKR_VAR_forge_scout_binary"; do
  [ -x "$binary" ] || {
    echo "required NICo VM binary is missing or not executable: $binary" >&2
    exit 1
  }
done
[ -f "$PKR_VAR_nico_hardware_shim_service" ] || {
  echo "required NICo VM service unit is missing: $PKR_VAR_nico_hardware_shim_service" >&2
  exit 1
}

if [ "${NICO_LOCAL_SKIP_BMC_BUILD:-false}" != true ]; then
  "$example_dir/build-bmc-mock.sh"
fi

if [ "${NICO_LOCAL_SKIP_DHCP_SERVER_BUILD:-false}" != true ]; then
  NICO_LOCAL_DHCP_SERVER_BUILD_IMAGE="localhost:5000/nico/forge-dhcp-server:$NICO_LOCAL_DHCP_SERVER_TAG" \
    "$example_dir/build-dhcp-server.sh" "$infra_source"
fi

if [ "${NICO_LOCAL_SKIP_DPU_AGENT_BUILD:-false}" != true ]; then
  NICO_LOCAL_DPU_AGENT_BUILD_IMAGE="localhost:5000/nico/forge-dpu-agent:$NICO_LOCAL_DPU_AGENT_TAG" \
    "$example_dir/build-dpu-agent.sh" "$infra_source"
fi

# The EVPN gateway image is consumed by k8s/router.yaml and by every DPU's
# hardware shim (nico-evpn container); nothing else builds it.
if [ "${NICO_LOCAL_SKIP_ROUTER_BUILD:-false}" != true ]; then
  "$example_dir/build-router.sh"
fi

# Native NICo extension services pull their images through socks.forge.
if [ "${NICO_LOCAL_SKIP_SOCKS_BUILD:-false}" != true ]; then
  "$example_dir/build-socks.sh"
fi

# vmctl hashes the recipe, external input files and inherited Packer arguments,
# then verifies local or registry content before deciding to run Packer.
rm -f "$dpu_serial_log"
if ! "$VM_BIN" --state-dir "$STATE_DIR" build -t nico-local/dpu-os "$example_dir/dpu"; then
  if [ -s "$dpu_serial_log" ]; then
    echo "=== DPU Packer guest serial log (last 400 lines) ===" >&2
    tail -n 400 "$dpu_serial_log" >&2
  else
    echo "DPU Packer guest serial log was not created: $dpu_serial_log" >&2
  fi
  exit 1
fi
unset PKR_VAR_nico_dpu_serial_log
materialize_cached_dpu_pxe_input
"$VM_BIN" --state-dir "$STATE_DIR" stack build -f "$VM_MANIFEST"
"$example_dir/build-pxe-artifacts.sh" "$infra_source"
if [ "$reset_deferred_vms" = true ]; then
  echo "Removing any incomplete directly injected DPU first boots before NICo attachment"
  "$VM_BIN" --state-dir "$STATE_DIR" stack down --force -f "$DEFERRED_VM_MANIFEST"
fi
stack_up_log="$phase_dir/stack-up.log"
if "$VM_BIN" --state-dir "$STATE_DIR" stack up --force -f "$initial_vm_manifest" >"$stack_up_log" 2>&1; then
  cat "$stack_up_log"
elif grep -q "stack machine configuration changed" "$stack_up_log"; then
  cat "$stack_up_log" >&2
  echo "Recreating the DANTE-owned NICo VM stack after its image configuration changed" >&2
  VM_BIN="$VM_BIN" VM_STATE_DIR="$STATE_DIR" "$example_dir/unexport-networks.sh"
  "$VM_BIN" --state-dir "$STATE_DIR" stack down --force --remove-orphans -f "$initial_vm_manifest"
  "$VM_BIN" --state-dir "$STATE_DIR" stack up --force -f "$initial_vm_manifest"
else
  cat "$stack_up_log" >&2
  exit 1
fi
VM_BIN="$VM_BIN" VM_STATE_DIR="$STATE_DIR" "$example_dir/export-networks.sh"

KUBECTL_BIN="$KUBECTL_BIN" KUBECONFIG="$KUBECONFIG" "$example_dir/attach-nico.sh"
KUBECTL_BIN="$KUBECTL_BIN" KUBECONFIG="$KUBECONFIG" "$example_dir/publish-site-root.sh"

if [ "$deployment_complete" != true ]; then
  echo "NICo attachment is ready; starting host PXE guests and $FORCE_INJECT directly injected DPU group(s)"
  "$VM_BIN" --state-dir "$STATE_DIR" stack up --force -f "$VM_MANIFEST"
  case "$(uname -m)" in
    aarch64|arm64)
      number=$((FORCE_INJECT + 1))
      while [ "$number" -le "$MACHINE_COUNT" ]; do
        machine="nico-local-host-$number"
        "$VM_BIN" --state-dir "$STATE_DIR" kill "$machine"
        "$VM_BIN" --state-dir "$STATE_DIR" machine detach-config-drive "$machine"
        "$VM_BIN" --state-dir "$STATE_DIR" start "$machine"
        number=$((number + 1))
      done
      ;;
  esac
fi
