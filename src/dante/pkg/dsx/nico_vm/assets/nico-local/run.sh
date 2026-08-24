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
: "${NICO_HARDWARE_SHIM_BINARY:?DANTE must stage the arm64 nico-hardware-shim binary}"
: "${NICO_FLINT_BINARY:?DANTE must stage the arm64 nico-flint binary}"
: "${NICO_HARDWARE_SHIM_SERVICE:?DANTE must stage the nico-hardware-shim systemd unit}"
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

install -d -m 0755 "$phase_dir"

[ "$#" -eq 1 ] || {
  echo "usage: $0 /path/to/infra-controller" >&2
  exit 2
}
infra_source=$(CDPATH= cd -- "$1" && pwd)

"$example_dir/build-arm64-nico.sh" "$infra_source"

export PKR_VAR_nico_hardware_shim_binary="$NICO_HARDWARE_SHIM_BINARY"
export PKR_VAR_nico_hardware_shim_service="$NICO_HARDWARE_SHIM_SERVICE"
export PKR_VAR_nico_flint_binary="$NICO_FLINT_BINARY"
export PKR_VAR_nico_forge_root_ca="$infra_source/dev/certs/forge_developer_local_only_root_cert_pem"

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

"$VM_BIN" --state-dir "$STATE_DIR" build -t nico-local/dpu-os \
  "$example_dir/dpu"
"$VM_BIN" --state-dir "$STATE_DIR" stack build -f "$example_dir/vm.yaml"
"$example_dir/build-pxe-artifacts.sh" "$infra_source"
"$VM_BIN" --state-dir "$STATE_DIR" stack up --force -f "$example_dir/vm.yaml"
VM_BIN="$VM_BIN" VM_STATE_DIR="$STATE_DIR" "$example_dir/export-networks.sh"

if ! "$KUBECTL_BIN" --kubeconfig "$KUBECONFIG" get crd network-attachment-definitions.k8s.cni.cncf.io >/dev/null 2>&1; then
  community_repos=$(sudo_cmd microk8s addons repo list)
  if ! printf '%s\n' "$community_repos" | awk 'NR > 1 && $1 == "community" { found=1 } END { exit !found }'; then
    sudo_cmd microk8s enable community
    touch "$phase_dir/multus-community-installed"
  fi
  sudo_cmd microk8s enable multus
  touch "$phase_dir/multus-installed"
fi
KUBECTL_BIN="$KUBECTL_BIN" KUBECONFIG="$KUBECONFIG" "$example_dir/attach-nico.sh"
VM_BIN="$VM_BIN" VM_STATE_DIR="$STATE_DIR" KUBECTL_BIN="$KUBECTL_BIN" KUBECONFIG="$KUBECONFIG" "$example_dir/verify.sh"
