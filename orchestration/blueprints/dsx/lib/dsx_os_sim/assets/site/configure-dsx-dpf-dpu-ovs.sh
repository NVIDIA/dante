#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
# DOCA OVS on the DPF DPUs uses the software datapath. With hw-offload on, its offload thread exhausts the emulated
# mlx5's HWS resources ("Memory allocation failure", EREMOTEIO) and aborts on ovs_refcount_unref(); a restart can then
# wedge it (br-sfc.mgmt refuses OpenFlow, so DPF cannot program the DPU). NICo's DPUFlavor sets hw-offload=true in the
# OVS database on every provisioning; this drop-in sets it back before each ovs-vswitchd start. BFB installs keep
# /etc/systemd (dpf-seed.sh), so it outlives reprovisioning.
#
# An OVS abort can still leave HBN's nl2doca dead behind a supervisord RUNNING state (dsx-dpu-nl2doca-heal.sh); the
# dsx-dpu-nl2doca-heal timer on each DPU checks it every 20 s and restarts it, logging every heal.
#
# The software datapath receives into DOCA OVS's packet pool. When the uplink MTU is raised on a running OVS, OVS
# keeps the pool it made for the 1500 MTU and frames over about 2 KiB are lost (dsx-dpu-ovs-pool-heal.sh); the
# dsx-dpu-ovs-pool-heal timer on each DPU checks the pool every 30 s and restarts ovs-vswitchd once when it is too
# small, logging what it saw and did.
set -Eeuo pipefail

readonly vm=${DSX_SITE_OPERATOR_HOME:-$HOME}/vm
assets=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
readonly assets
# The DPF-managed DPUs, one per DPF unit (configure-dsx-dpu-bmc-proxy.sh fronts their BMCs).
readonly dpus=(
  dh-dpu dh2-dpu dhs-dpu
  dh3-dpu
)
readonly dropin=/etc/systemd/system/ovs-vswitchd.service.d/40-dsx-ovs-software-datapath.conf

for dpu in "${dpus[@]}"; do
  # A blank DPF DPU gets the stock BFB over RShim, whose bf.cfg suffix carries the same setting
  # (dpf-bfcfg/30-dsx-emulated-mlx5.conf); it has no OS to reach yet.
  if [[ $("$vm" inspect "$dpu" | python3 -c 'import json,sys; print(json.load(sys.stdin)["image"])') == nico-local/blank-dpu ]]; then
    printf 'dpu %-8s ovs-vswitchd: hw-offload=false from the BFB bf.cfg suffix\n' "$dpu"
    continue
  fi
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

  for file in dsx-dpu-nl2doca-heal.sh dsx-dpu-nl2doca-heal.service dsx-dpu-nl2doca-heal.timer; do
    "$vm" cp "$assets/$file" "$dpu:/tmp/$file"
  done
  "$vm" shell "$dpu" -- sudo sh -c '
    set -e
    install -m 0755 /tmp/dsx-dpu-nl2doca-heal.sh /usr/local/sbin/dsx-dpu-nl2doca-heal
    install -m 0644 /tmp/dsx-dpu-nl2doca-heal.service /tmp/dsx-dpu-nl2doca-heal.timer /etc/systemd/system/
    rm -f /tmp/dsx-dpu-nl2doca-heal.sh /tmp/dsx-dpu-nl2doca-heal.service /tmp/dsx-dpu-nl2doca-heal.timer
    systemctl daemon-reload
    systemctl enable --now --quiet dsx-dpu-nl2doca-heal.timer
  ' </dev/null
  printf 'dpu %-8s nl2doca: checked and healed every 20 s (dsx-dpu-nl2doca-heal.timer)\n' "$dpu"

  for file in dsx-dpu-ovs-pool-heal.sh dsx-dpu-ovs-pool-heal.service dsx-dpu-ovs-pool-heal.timer; do
    "$vm" cp "$assets/$file" "$dpu:/tmp/$file"
  done
  "$vm" shell "$dpu" -- sudo sh -c '
    set -e
    install -m 0755 /tmp/dsx-dpu-ovs-pool-heal.sh /usr/local/sbin/dsx-dpu-ovs-pool-heal
    install -m 0644 /tmp/dsx-dpu-ovs-pool-heal.service /tmp/dsx-dpu-ovs-pool-heal.timer /etc/systemd/system/
    rm -f /tmp/dsx-dpu-ovs-pool-heal.sh /tmp/dsx-dpu-ovs-pool-heal.service /tmp/dsx-dpu-ovs-pool-heal.timer
    systemctl daemon-reload
    systemctl enable --now --quiet dsx-dpu-ovs-pool-heal.timer
  ' </dev/null
  printf 'dpu %-8s OVS packet pool: checked every 30 s, one restart when too small (dsx-dpu-ovs-pool-heal.timer)\n' "$dpu"
done
