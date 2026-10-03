#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
# Runs only inside the owned modeled-DPF ToR. Native DPU ports and HBN stay intact.
set -euo pipefail
controller=__CONTROLLER__
gateway=__GATEWAY__
owner=__OWNER__
for command in ip bridge vtysh nft python3; do command -v "$command" >/dev/null; done
[[ $(cat /etc/dante-dpf-services/owner) == "$owner" ]]
[[ -f /run/nico-fabric-ready ]]
# The existing fabric AS, peers and peer-generation recipe remain authoritative.
vtysh -c 'show running-config' | grep -qx 'router bgp 65000'
for port in dpu1 dpu2 dpu3 dpu1b dpu2b dpu3b; do ip link show "$port" >/dev/null; done
admin=
for entry in /sys/class/net/*; do
  [[ $(cat "$entry/address") != 52:54:00:30:00:fe ]] || admin=${entry##*/}
done
[[ -n "$admin" ]] || { echo 'services gateway requires the reserved admin NIC (52:54:00:30:00:fe)' >&2; exit 1; }
if [[ $admin != svcadmin ]]; then
  ip link set "$admin" down
  ip link set "$admin" name svcadmin
fi
# The dedicated NIC has no other role. Drop DHCP from this link only; keep the
# image's default NIC, six native DPU peers and their networkd configuration.
networkctl reload
networkctl reconfigure svcadmin
ip -4 address flush dev svcadmin
if ip link show dsx-services >/dev/null 2>&1; then
  [[ $(cat /sys/class/net/dsx-services/ifalias) == "$owner" ]] || { echo 'unowned services VRF' >&2; exit 1; }
else
  ip link add dsx-services type vrf table 10050100
  ip link set dsx-services alias "$owner"
fi
ip link set dsx-services up
ip link set svcadmin master dsx-services
ip link set svcadmin mtu 1500 up
ip address replace "$gateway/24" dev svcadmin
ip address replace 10.120.0.1/32 dev lo
ip route replace table 10050100 unreachable default metric 4278198272
ip route replace table 10050100 "$controller/32" dev svcadmin
ip route replace table 10050100 192.168.49.201/32 dev svcadmin
ip route replace table 10050100 192.168.50.1/32 via 192.168.49.1 dev svcadmin
# Recreate only our named EVPN links. Ownership is checked before deletion.
for link in dsx-svi50100 dsx-vxlan dsx-evpn; do
  if ip link show "$link" >/dev/null 2>&1; then
    [[ $(cat "/sys/class/net/$link/ifalias") == "$owner" ]] || exit 1
    ip link del "$link"
  fi
done
ip link add dsx-evpn type bridge vlan_filtering 1 vlan_default_pvid 0
ip link set dsx-evpn alias "$owner" address 02:00:00:50:10:01 addrgenmode none
ip link add dsx-vxlan type vxlan local 10.120.0.1 dstport 4789 external vnifilter nolearning
ip link set dsx-vxlan alias "$owner" master dsx-evpn address 02:00:00:50:10:01 addrgenmode none
bridge link set dev dsx-vxlan vlan_tunnel on neigh_suppress on learning off
bridge vlan add dev dsx-evpn vid 100 self
bridge vlan add dev dsx-vxlan vid 100
bridge vni add dev dsx-vxlan vni 50100
bridge vlan add dev dsx-vxlan vid 100 tunnel_info id 50100
ip link add dsx-svi50100 link dsx-evpn type vlan id 100
ip link set dsx-svi50100 alias "$owner" master dsx-services address 02:00:00:50:10:01 addrgenmode none
ip link set dsx-vxlan mtu 1450 up
# Linux requires the VLAN's lower device to be up before the VLAN is raised.
ip link set dsx-evpn up
ip link set dsx-svi50100 mtu 1450 up
touch /etc/dante-dpf-services/links-ready
sysctl -w net.ipv4.ip_forward=1 net.ipv4.conf.all.rp_filter=0 net.ipv4.conf.default.rp_filter=0
for link in svcadmin dsx-services dsx-svi50100; do sysctl -w "net.ipv4.conf.$link.rp_filter=0"; done
# Guest-local NAT; no host firewall changes. Preserve PXE client source identity.
read -r egress via < <(ip -j -4 route show table main default | python3 -c 'import json,sys; r=json.load(sys.stdin); assert len(r)==1 and r[0].get("gateway"); print(r[0]["dev"],r[0]["gateway"])')
[[ $egress != svcadmin && $egress != dpu* ]]
ip route replace table 10050100 default via "$via" dev "$egress" onlink metric 100
if ! ip rule show | grep -q 'to 7.243.100.0/25 lookup 10050100'; then
  ! ip rule show | grep -q '^900:' || { echo 'routing rule priority900 is already occupied' >&2; exit 1; }
  ip rule add to 7.243.100.0/25 lookup 10050100 priority 900
fi
# Disable bridge hooks only inside this ToR VM: the rules below apply to routed
# traffic; tunneled DPU frames must not enter guest IP firewall hooks.
for knob in bridge-nf-call-iptables bridge-nf-call-ip6tables; do
  [[ ! -f /proc/sys/net/bridge/$knob ]] || sysctl -w "net.bridge.$knob=0"
done
if nft list table ip dante_dpf_services >/dev/null 2>&1; then
  [[ -f /etc/dante-dpf-services/nft-ready ]] || { echo 'unowned nft table' >&2; exit 1; }
  nft delete table ip dante_dpf_services
fi
nft -f - <<NFT
table ip dante_dpf_services {
 chain postrouting {
  type nat hook postrouting priority srcnat; policy accept;
  oifname "$egress" ip saddr 7.243.100.0/25 counter masquerade
  oifname "svcadmin" ip saddr 7.243.100.0/25 ip daddr { 192.168.49.1, 192.168.50.1 } udp dport 53 counter masquerade
  oifname "svcadmin" ip saddr 7.243.100.0/25 ip daddr 192.168.50.1 tcp dport 53 counter masquerade
  oifname "svcadmin" ip saddr 7.243.100.0/25 ip daddr 192.168.49.1 tcp dport { 53, 443, 5000 } counter masquerade
 }
}
NFT
touch /etc/dante-dpf-services/nft-ready
vtysh -C -f /etc/dante-dpf-services/frr.conf
vtysh -f /etc/dante-dpf-services/frr.conf
