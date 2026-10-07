#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail
source "$DANTE_DPF_SOURCE/dante/setup-functions.sh"

# Finish lab configuration before Expected Machines can start installation.
# The tenant control plane and its system applications exist without DPU nodes.
VM_BIN="$VM_BIN" bash "$example_dir/check-native-stack.sh" false
"$DANTE_DPF_SOURCE/library/nico/lab/publish-site-root.sh" --pxe-only
host_kube wait --for=jsonpath='{.status.phase}'=Ready \
  "dpucluster/$cluster" -n "$namespace" --timeout=15m >/dev/null
verify_runtime_cluster_artifacts
record_routed_state() {
  local status=$?
  trap - EXIT
  python3 "$DANTE_DPF_SOURCE/dante/k8s_state.py" "$DANTE_DPF_RUNTIME" after || exit 1
  exit "$status"
}
trap record_routed_state EXIT
python3 "$DANTE_DPF_SOURCE/dante/routed-services.py" setup
ensure_multus_crd
configure_flannel_interface
VM_BIN="$VM_BIN" bash "$example_dir/configure-dpf-topology.sh"
bash "$(dirname -- "${BASH_SOURCE[0]}")/wait-bfb.sh"
