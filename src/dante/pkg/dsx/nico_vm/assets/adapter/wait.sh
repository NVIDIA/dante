#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail
source "$DANTE_DPF_SOURCE/dante/wait-functions.sh"

# Expected Machine registration already triggered NICo/DPF. Observe the exact
# modeled devices and controller results without changing their configuration.
declare -a dpu_names
for number in 1 2 3; do
  serial=$(printf 'MT020000%02d0003' "$number")
  device=$(wait_for_object_name dpudevices \
    ".items[] | select(.spec.serialNumber == \"$serial\") | .metadata.name" \
    "DPUDevice with serial $serial")
  dpu_names[$number]=$(wait_for_object_name dpus \
    ".items[] | select(.spec.dpuDeviceName == \"$device\") | .metadata.name" \
    "DPU allocated to $device")
done
for number in 1 2 3; do
  dpu=${dpu_names[$number]}
  echo "waiting for DPF to provision $dpu and enroll it in $cluster"
  wait_for_dpu_node "$dpu"
  # A DPU is ready once it has pulled its service images. Allow for a first
  # deployment that still has to download them through the host caches.
  dpu_kube wait --for=condition=Ready "node/$dpu" --timeout=30m >/dev/null
  host_kube wait --for=jsonpath='{.status.phase}'=Ready \
    "dpu/$dpu" -n "$namespace" --timeout=30m >/dev/null
done
configure_virtual_network_attachments
wait_for_virtual_hardware_consumers
VM_BIN="$VM_BIN" bash "$example_dir/configure-dpf-topology.sh"
configure_virtual_host_interface
wait_for_hbn_hardware
verify_dpu_agent_networking
