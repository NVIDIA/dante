#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail
source "$DANTE_DPF_SOURCE/dante/setup-functions.sh"

# Finish lab configuration before Expected Machines can start installation.
# The tenant control plane and its system applications exist without DPU nodes.
# DANTE adds one ToR management attachment beyond the upstream topology.
# Validate it explicitly, then apply the upstream native dual-uplink checks.
"$VM_BIN" --state-dir "$VM_STATE_DIR" ps --format json | jq -e '
  (.machines[] | select(.name == "nico-local-dpf-tor") |
    [.nics[] | select(.network_name == "nico-local-dpf-admin")] |
    length == 1) as $management |
  if $management then
    (.machines[] | select(.name == "nico-local-dpf-tor") | .nics) |=
      map(select(.network_name != "nico-local-dpf-admin"))
  else error("DANTE ToR requires exactly one admin attachment") end
' | jq -e --argjson allow_empty false --argjson count "$NICO_LOCAL_HOST_COUNT" \
  -f "$example_dir/dpu/native-stack.jq" >/dev/null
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
