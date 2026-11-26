#!/bin/sh
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
#
# DANTE's configure-admin-fabric.sh on the fabric router: bridge one DPU's admin L2 VNI into an admin network.
# Usage: stitch-admin-vni.sh VNI DPU_FABRIC_IP VLAN ADMIN_BRIDGE   (e.g. 1024600 10.120.0.23 103 br-dhadmin)
set -eu
vni=$1 remote=$2 vlan=$3 admin_bridge=$4
for number in "$vni" "$vlan"; do
  case "$number" in ''|*[!0-9]*) echo "VNI and VLAN must be numbers" >&2; exit 2 ;; esac
done
if [ "$vni" -lt 1 ] || [ "$vni" -gt 16777215 ] || [ "$vlan" -lt 2 ] || [ "$vlan" -gt 4094 ]; then
  echo "VNI or VLAN out of range" >&2
  exit 2
fi
case "$remote" in 10.120.0.[0-9]|10.120.0.[0-9][0-9]|10.120.0.[0-9][0-9][0-9]) ;; *) echo "DPU fabric IP must be in 10.120.0.0/24" >&2; exit 2 ;; esac
case "$admin_bridge" in br-admin|br-dhadmin) ;; *) echo "admin bridge must be br-admin or br-dhadmin" >&2; exit 2 ;; esac
host_link=nico-a$vlan router_link=nico-r$vlan
bridge vlan add dev br-evpn vid "$vlan" self
bridge vlan add dev vxlan-evpn vid "$vlan"
bridge -j vni show dev vxlan-evpn | grep -q "\"vni\":${vni}[,}]" || bridge vni add dev vxlan-evpn vni "$vni"
bridge -j vlan tunnelshow dev vxlan-evpn | grep -q "\"tunid\":${vni}[,}]" || bridge vlan add dev vxlan-evpn vid "$vlan" tunnel_info id "$vni"
bridge fdb append 00:00:00:00:00:00 dev vxlan-evpn dst "$remote" src_vni "$vni" vni "$vni" self permanent 2>/dev/null || true
if ! ip link show "$host_link" >/dev/null 2>&1; then
  ip link add "$host_link" type veth peer name "$router_link"
fi
ip link set "$host_link" master "$admin_bridge" mtu 1450 up
ip link set "$router_link" master br-evpn mtu 1450 up
bridge vlan add dev "$router_link" vid "$vlan" pvid untagged
echo "stitched admin VNI $vni (vlan $vlan, DPU $remote) into $admin_bridge"
