#!/bin/sh
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

set -eu

example_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
repo_root=$(CDPATH= cd -- "$example_dir/../.." && pwd)
VM_BIN=${VM_BIN:-$repo_root/build/bin/vm}
STATE_DIR=${VM_STATE_DIR:-$repo_root/.state}
KUBECTL_BIN=${KUBECTL_BIN:-/snap/microk8s/current/kubectl}
KUBECONFIG=${KUBECONFIG:-$HOME/.kube/config}
NICO_LOCAL_BMC_TAG=${NICO_LOCAL_BMC_TAG:-nico-local}
NICO_LOCAL_DPU_AGENT_TAG=${NICO_LOCAL_DPU_AGENT_TAG:-nico-local}
NICO_LOCAL_DHCP_SERVER_TAG=${NICO_LOCAL_DHCP_SERVER_TAG:-nico-local}
NICO_HARDWARE_SHIM_SOURCE=${NICO_HARDWARE_SHIM_SOURCE:-$repo_root/../nico-hardware-shim}
export NICO_LOCAL_BMC_TAG
export NICO_LOCAL_BMC_IMAGE=${NICO_LOCAL_BMC_IMAGE:-10.0.2.2:5000/nico/bmc-mock:$NICO_LOCAL_BMC_TAG}
export NICO_LOCAL_DPU_AGENT_IMAGE=${NICO_LOCAL_DPU_AGENT_IMAGE:-10.0.2.2:5000/nico/forge-dpu-agent:$NICO_LOCAL_DPU_AGENT_TAG}
export NICO_LOCAL_DHCP_SERVER_IMAGE=${NICO_LOCAL_DHCP_SERVER_IMAGE:-10.0.2.2:5000/nico/forge-dhcp-server:$NICO_LOCAL_DHCP_SERVER_TAG}
phase_dir=${NICO_VM_PHASE_DIR:-$STATE_DIR/dante-phases}

sudo_cmd() {
  if [ -n "${SUDO_PASSWORD:-}" ]; then
    printf '%s\n' "$SUDO_PASSWORD" | sudo -S -p '' -- "$@"
  else
    sudo -n -- "$@"
  fi
}

registry_has_architecture() {
  repository=$1
  tag=$2
  architecture=$3
  curl -fsS \
    -H 'Accept: application/vnd.oci.image.index.v1+json, application/vnd.docker.distribution.manifest.list.v2+json' \
    "http://127.0.0.1:5000/v2/$repository/manifests/$tag" 2>/dev/null |
    jq -e --arg architecture "$architecture" \
      'any(.manifests[]?; .platform.architecture == $architecture)' >/dev/null
}

install -d -m 0755 "$phase_dir"

[ "$#" -eq 1 ] || {
  echo "usage: $0 /path/to/infra-controller" >&2
  exit 2
}
infra_source=$(CDPATH= cd -- "$1" && pwd)

"$example_dir/build-arm64-nico.sh" "$infra_source"

[ -f "$NICO_HARDWARE_SHIM_SOURCE/go.mod" ] || {
  echo "NICo hardware shim source is missing: $NICO_HARDWARE_SHIM_SOURCE" >&2
  echo "set NICO_HARDWARE_SHIM_SOURCE to the standalone Go product checkout" >&2
  exit 1
}
just --justfile "$NICO_HARDWARE_SHIM_SOURCE/Justfile" build-linux-amd64
just --justfile "$NICO_HARDWARE_SHIM_SOURCE/Justfile" build-linux-arm64
export PKR_VAR_nico_hardware_shim_binary="$NICO_HARDWARE_SHIM_SOURCE/build/linux-arm64/nico-hardware-shim"
export PKR_VAR_nico_hardware_shim_service="$NICO_HARDWARE_SHIM_SOURCE/packaging/systemd/nico-hardware-shim.service"
export PKR_VAR_nico_dpu_bootstrap_binary="$NICO_HARDWARE_SHIM_SOURCE/build/linux-arm64/nico-dpu-bootstrap"
export PKR_VAR_nico_dpu_bootstrap_service="$NICO_HARDWARE_SHIM_SOURCE/packaging/systemd/nico-dpu-bootstrap.service"
export PKR_VAR_nico_flint_binary="$NICO_HARDWARE_SHIM_SOURCE/build/linux-arm64/nico-flint"
export PKR_VAR_nico_scout_binary="$infra_source/target-arm64-local/aarch64-unknown-linux-gnu/release/forge-scout"
export PKR_VAR_nico_host_discovery_binary="$NICO_HARDWARE_SHIM_SOURCE/build/bin/nico-host-discovery"
export PKR_VAR_nico_host_discovery_service="$NICO_HARDWARE_SHIM_SOURCE/packaging/systemd/nico-host-discovery.service"
export PKR_VAR_nico_redfish_overlay_binary="$NICO_HARDWARE_SHIM_SOURCE/build/bin/nico-redfish-overlay"
export PKR_VAR_nico_redfish_overlay_service="$NICO_HARDWARE_SHIM_SOURCE/packaging/systemd/nico-redfish-overlay.service"

for binary in \
  "$PKR_VAR_nico_hardware_shim_binary" \
  "$PKR_VAR_nico_dpu_bootstrap_binary" \
  "$PKR_VAR_nico_flint_binary" \
  "$PKR_VAR_nico_scout_binary" \
  "$PKR_VAR_nico_host_discovery_binary" \
  "$PKR_VAR_nico_redfish_overlay_binary"; do
  [ -x "$binary" ] || {
    echo "required NICo VM binary is missing or not executable: $binary" >&2
    exit 1
  }
done
for service in \
  "$PKR_VAR_nico_hardware_shim_service" \
  "$PKR_VAR_nico_dpu_bootstrap_service" \
  "$PKR_VAR_nico_host_discovery_service" \
  "$PKR_VAR_nico_redfish_overlay_service"; do
  [ -f "$service" ] || {
    echo "required NICo VM service unit is missing: $service" >&2
    exit 1
  }
done

if [ "${NICO_LOCAL_SKIP_BMC_BUILD:-false}" != true ] && ! curl -fsS \
  -H 'Accept: application/vnd.oci.image.index.v1+json, application/vnd.docker.distribution.manifest.list.v2+json' \
  "http://127.0.0.1:5000/v2/nico/bmc-mock/manifests/$NICO_LOCAL_BMC_TAG" >/dev/null 2>&1; then
  "$example_dir/build-bmc-mock.sh" "$infra_source"
fi

if [ "${NICO_LOCAL_SKIP_DHCP_SERVER_BUILD:-false}" != true ] && \
  ! registry_has_architecture nico/forge-dhcp-server "$NICO_LOCAL_DHCP_SERVER_TAG" arm64; then
  NICO_LOCAL_DHCP_SERVER_BUILD_IMAGE="localhost:5000/nico/forge-dhcp-server:$NICO_LOCAL_DHCP_SERVER_TAG" \
    "$example_dir/build-dhcp-server.sh" "$infra_source"
fi

if [ "${NICO_LOCAL_SKIP_DPU_AGENT_BUILD:-false}" != true ] && \
  ! registry_has_architecture nico/forge-dpu-agent "$NICO_LOCAL_DPU_AGENT_TAG" arm64; then
  NICO_LOCAL_DPU_AGENT_BUILD_IMAGE="localhost:5000/nico/forge-dpu-agent:$NICO_LOCAL_DPU_AGENT_TAG" \
    "$example_dir/build-dpu-agent.sh" "$infra_source"
fi

"$VM_BIN" --state-dir "$STATE_DIR" build -t nico-local/dpu-os \
  "$example_dir/dpu"
"$VM_BIN" --state-dir "$STATE_DIR" stack build -f "$example_dir/vm.yaml"
"$example_dir/build-pxe-artifacts.sh" "$infra_source"
"$VM_BIN" --state-dir "$STATE_DIR" stack up --force -f "$example_dir/vm.yaml"
VM_BIN="$VM_BIN" VM_STATE_DIR="$STATE_DIR" NICO_HARDWARE_SHIM_SOURCE="$NICO_HARDWARE_SHIM_SOURCE" \
  "$example_dir/start-power-controller.sh"
VM_BIN="$VM_BIN" VM_STATE_DIR="$STATE_DIR" "$example_dir/export-networks.sh"

if ! "$KUBECTL_BIN" --kubeconfig "$KUBECONFIG" get crd network-attachment-definitions.k8s.cni.cncf.io >/dev/null 2>&1; then
  sudo_cmd microk8s enable multus
  touch "$phase_dir/multus-installed"
fi
KUBECTL_BIN="$KUBECTL_BIN" KUBECONFIG="$KUBECONFIG" "$example_dir/attach-nico.sh"
VM_BIN="$VM_BIN" VM_STATE_DIR="$STATE_DIR" KUBECTL_BIN="$KUBECTL_BIN" KUBECONFIG="$KUBECONFIG" "$example_dir/verify.sh"
