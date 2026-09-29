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
ensure_multus_crd
configure_flannel_interface
VM_BIN="$VM_BIN" bash "$example_dir/configure-dpf-topology.sh"
# The NICo release stages re-apply deploy/nico-system/external-services.yaml on every
# deploy-nico run, which sets the PXE services back to LoadBalancer after attach-nico.sh
# (first activation) made them ClusterIP. Re-converge them here so reruns keep the PXE pod
# as the sole owner of the lab PXE address (verify.sh asserts ClusterIP).
for service in nico-pxe-external nico-pxe-external-80; do
  host_kube annotate service "$service" -n nico-system \
    metallb.universe.tf/loadBalancerIPs="${NICO_SITE_PXE_VIP:-192.168.49.201}" --overwrite >/dev/null
  host_kube patch service "$service" -n nico-system --type merge -p '{"spec":{"type":"ClusterIP"}}' >/dev/null
done
bash "$(dirname -- "${BASH_SOURCE[0]}")/wait-bfb.sh"
