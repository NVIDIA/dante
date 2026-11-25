#!/bin/sh
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
#
# DANTE's nico-local router start.sh (k8s/router.yaml) for the DSX site simulator: the services VRF's leg is a
# port on the site-admin bridge instead of a Multus interface, and tenant egress leaves through site-admin.
set -eux
admin_address=10.44.0.254/24
admin_gateway=10.44.0.1
sim_prefix=10.44.0.0/15
# configure-dsx-fabric-router.sh's tenant prefixes outside sim_prefix (its admin /25s are inside it).
tenant_site_prefixes='{ 10.46.0.0/16, 10.200.0.0/15 }'
ip link show services >/dev/null 2>&1 || ip link add services type vrf table 10050100
ip link set services up
ip link show br-admin >/dev/null 2>&1 || ip link add br-admin type bridge
ip link set br-admin up
ip address flush dev admin0 scope global
ip link set admin0 master br-admin up
# Data hall admin leg: an L2-only port on dh-admin; admin VNIs are stitched to it like to br-admin.
dh_admin_mac=52:54:00:20:00:03
dh_admin_if=$(ip -o link | awk -v m="$dh_admin_mac" 'tolower($0) ~ m {sub(":", "", $2); sub("@.*", "", $2); print $2; exit}')
if [ -n "$dh_admin_if" ]; then
  ip link show br-dhadmin >/dev/null 2>&1 || ip link add br-dhadmin type bridge
  ip link set br-dhadmin up
  ip address flush dev "$dh_admin_if" scope global
  ip link set "$dh_admin_if" master br-dhadmin up
fi
# The DPF DPUs' HBN uplinks (p0, p1): IPv6 link-local only, for unnumbered BGP.
for uplink in dhdpu-p0:52:54:00:30:03:01 dhdpu-p1:52:54:00:30:03:11 \
  dh2dpu-p0:52:54:00:30:04:01 dh2dpu-p1:52:54:00:30:04:11 \
  dhsdpu-p0:52:54:00:30:02:01 dhsdpu-p1:52:54:00:30:02:11 \
  dh3dpu-p0:52:54:00:30:05:01 dh3dpu-p1:52:54:00:30:05:11; do
  name=${uplink%%:*} mac=${uplink#*:}
  current=$(ip -o link | awk -v m="$mac" 'tolower($0) ~ m {sub(":", "", $2); sub("@.*", "", $2); print $2; exit}')
  [ -n "$current" ] || continue
  if [ "$current" != "$name" ]; then
    ip link set "$current" down
    ip link set "$current" name "$name"
  fi
  sysctl -w "net.ipv6.conf.$name.disable_ipv6=0"
  ip address flush dev "$name" scope global
  ip link set "$name" mtu 9216 up
done
ip link show bmcadmin >/dev/null 2>&1 || ip link add bmcadmin type veth peer name bmcadmin-p
ip link set bmcadmin-p master br-admin up
ip link set bmcadmin master services up
ip address replace "$admin_address" dev bmcadmin
ip route replace table 10050100 unreachable default metric 4278198272
ip route replace table 10050100 default via "$admin_gateway" dev bmcadmin metric 100
for link in svi50100 vxlan-evpn br-evpn; do
  ip link show "$link" >/dev/null 2>&1 && ip link del "$link"
done
ip link add br-evpn type bridge vlan_filtering 1 vlan_default_pvid 0
ip link set br-evpn address 02:00:00:50:10:01 addrgenmode none
ip link add vxlan-evpn type vxlan local 10.120.0.1 dstport 4789 external vnifilter nolearning
ip link set vxlan-evpn master br-evpn address 02:00:00:50:10:01 addrgenmode none
bridge link set dev vxlan-evpn vlan_tunnel on neigh_suppress on learning off
bridge vlan add dev br-evpn vid 100 self
bridge vlan add dev vxlan-evpn vid 100
bridge vni add dev vxlan-evpn vni 50100
bridge vlan add dev vxlan-evpn vid 100 tunnel_info id 50100
ip link add svi50100 link br-evpn type vlan id 100
ip link set svi50100 master services address 02:00:00:50:10:01 addrgenmode none
# The data hall's HBN admin VRF (site config [fnn.admin_vpc] vpc_vni 61326): an L3 VNI gateway, as DANTE's
# nico-local-dpf ToR builds one from learned routes (fabric/evpn-gateway.py). It leaks routes with the services VRF.
ip link show hbnadmin >/dev/null 2>&1 || ip link add hbnadmin type vrf table 10061326
ip link set hbnadmin up
bridge vlan add dev br-evpn vid 3001 self
bridge vlan add dev vxlan-evpn vid 3001
bridge vni add dev vxlan-evpn vni 61326
bridge vlan add dev vxlan-evpn vid 3001 tunnel_info id 61326
ip link add svi61326 link br-evpn type vlan id 3001
ip link set svi61326 master hbnadmin address 02:00:00:61:32:60 addrgenmode none
ip route replace table 10061326 unreachable default metric 4278198272
# The CSC NICo's HBN admin VRF (its [fnn.admin_vpc] vpc_vni 61325, served by the DHS DPU), on a VLAN outside
# tenant-gateways.py's 3002-4001.
ip link show hbnadmin-csc >/dev/null 2>&1 || ip link add hbnadmin-csc type vrf table 10061325
ip link set hbnadmin-csc up
bridge vlan add dev br-evpn vid 3000 self
bridge vlan add dev vxlan-evpn vid 3000
bridge vni add dev vxlan-evpn vni 61325
bridge vlan add dev vxlan-evpn vid 3000 tunnel_info id 61325
ip link add svi61325 link br-evpn type vlan id 3000
ip link set svi61325 master hbnadmin-csc address 02:00:00:61:32:50 addrgenmode none
ip route replace table 10061325 unreachable default metric 4278198272
ip link set vxlan-evpn mtu 1450
ip link set svi50100 mtu 1450
ip link set svi61326 mtu 1450
ip link set svi61325 mtu 1450
ip link set vxlan-evpn up
ip link set br-evpn up
ip link set svi50100 up
ip link set svi61326 up
ip link set svi61325 up
# Rebuilding br-evpn drops the admin VNIs stitch-dsx-admin-vni.sh bridged in; restore them.
if [ -f /configuration/admin-vnis ]; then
  while read -r vni remote vlan admin_bridge; do
    sh /configuration/stitch-admin-vni.sh "$vni" "$remote" "$vlan" "$admin_bridge" ||
      echo "skipping admin VNI $vni: replay failed" >&2
  done </configuration/admin-vnis
fi
sysctl -w net.ipv4.ip_forward=1
sysctl -w net.ipv4.conf.all.rp_filter=0
sysctl -w net.ipv4.conf.default.rp_filter=0
sysctl -w net.ipv4.conf.svi50100.rp_filter=0
sysctl -w net.ipv4.conf.services.rp_filter=0
sysctl -w net.ipv4.conf.svi61326.rp_filter=0
sysctl -w net.ipv4.conf.hbnadmin.rp_filter=0
sysctl -w net.ipv4.conf.svi61325.rp_filter=0
sysctl -w net.ipv4.conf.hbnadmin-csc.rp_filter=0
sysctl -w net.bridge.bridge-nf-call-iptables=0 || true
sysctl -w net.bridge.bridge-nf-call-ip6tables=0 || true
# Tenants reach the CSC un-NATed (the site gateway routes the tenant prefixes back here); other egress is NATed.
nft list table ip nico_egress >/dev/null 2>&1 && nft delete table ip nico_egress
nft -f - <<NFT
table ip nico_egress {
  chain postrouting {
    type nat hook postrouting priority srcnat; policy accept;
    oifname "bmcadmin" ip saddr $tenant_site_prefixes ip daddr != $sim_prefix counter masquerade
  }
}
NFT
# DPU EVPN links are 1450 (DANTE); clamp routed tenant TCP so 1500-byte site-admin senders fit.
nft list table ip nico_mss >/dev/null 2>&1 && nft delete table ip nico_mss
nft -f - <<NFT
table ip nico_mss {
  chain forward {
    type filter hook forward priority mangle; policy accept;
    ip saddr $tenant_site_prefixes tcp flags syn tcp option maxseg size set 1410
    ip daddr $tenant_site_prefixes tcp flags syn tcp option maxseg size set 1410
  }
}
NFT
# Stitched admin VNIs are 1450 too, and bridged: clamp TCP crossing the stitch veths (hosts PXE-boot over them).
nft list table bridge nico_admin_mss >/dev/null 2>&1 && nft delete table bridge nico_admin_mss
nft -f - <<NFT
table bridge nico_admin_mss {
  chain forward {
    type filter hook forward priority 0; policy accept;
    iifname "nico-a*" tcp flags syn tcp option maxseg size set 1410
    oifname "nico-a*" tcp flags syn tcp option maxseg size set 1410
  }
}
NFT
install -m 0644 /configuration/frr.conf /etc/frr/frr.conf
sed -i 's/^bgpd=no$/bgpd=yes/' /etc/frr/daemons
install -d -o frr -g frr /var/run/frr
exec /usr/lib/frr/watchfrr zebra mgmtd bgpd staticd
