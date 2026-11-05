#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
# DOCA OVS on the DPF DPUs uses the software datapath. With hw-offload on, its offload thread exhausts the emulated
# mlx5's HWS resources ("Memory allocation failure", EREMOTEIO) and aborts on ovs_refcount_unref(); a restart can then
# wedge it (br-sfc.mgmt refuses OpenFlow, so DPF cannot program the DPU). NICo's DPUFlavor sets hw-offload=true in the
# OVS database on every provisioning; this drop-in sets it back before each ovs-vswitchd start. BFB installs keep
# /etc/systemd (dpf-seed.sh), so it outlives reprovisioning.
set -Eeuo pipefail

readonly vm=${DSX_SITE_OPERATOR_HOME:-$HOME}/vm
# The DPF-managed DPUs, one per DPF unit (configure-dsx-dpu-bmc-proxy.sh fronts their BMCs).
readonly dpus=(dh-dpu dh2-dpu dhs-dpu dh3-dpu)
readonly dropin=/etc/systemd/system/ovs-vswitchd.service.d/40-dsx-ovs-software-datapath.conf

for dpu in "${dpus[@]}"; do
  "$vm" shell "$dpu" -- sudo sh -c '
    set -e
    install -d -m 0755 "${1%/*}"
    printf "%s\n" "[Service]" \
      "ExecStartPre=/usr/bin/ovs-vsctl --no-wait set Open_vSwitch . other_config:hw-offload=false" >"$1.pending"
    chmod 0644 "$1.pending"
    mv -f "$1.pending" "$1"
    systemctl daemon-reload
    ovs-vsctl --no-wait --timeout 15 set Open_vSwitch . other_config:hw-offload=false 2>/dev/null || true
  ' sh "$dropin" </dev/null
  printf 'dpu %-8s ovs-vswitchd: hw-offload=false before each start\n' "$dpu"
done
