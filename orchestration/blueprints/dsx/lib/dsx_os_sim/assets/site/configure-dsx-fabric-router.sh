#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
#
# Start DANTE's fabric router on site-router and route the tenant prefixes to it from the
# outer host. A topology without the router (x86) has nothing to configure.
set -Eeuo pipefail

readonly vm=${DSX_SITE_OPERATOR_HOME:-$HOME}/vm
assets=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
readonly assets
readonly router=site-router
readonly router_admin=10.44.0.254
# DANTE's tenant range, the site configuration's NICo fabric prefixes (10.200.0.0/16 CSC, 10.201.0.0/16 data hall), the
# data hall NICo's admin network, which each data hall DPF DPU's HBN serves (two /25s, over the dh-admin bridge's /24),
# and the CSC NICo's admin network, which the DHS DPU's HBN serves (two /25s).
readonly tenant_prefixes=(10.46.0.0/16 10.200.0.0/15 10.45.0.0/25 10.45.0.128/25 10.44.4.0/25 10.44.4.128/25)
readonly route_unit=/etc/systemd/system/dsx-site-tenant-route.service
# HBN denies instances the CSC NICo's deny_prefixes (10.44.0.0/25), so the outer host reaches instances from an
# upper-half site-admin address.
readonly operator_src=10.44.0.253
route_extra="; dev=\$\$(/usr/sbin/ip -o -4 addr show to 10.44.0.1/32 | cut -d\" \" -f2); /usr/sbin/ip addr replace $operator_src/32 dev \$\$dev"
route_extra+="; for prefix in 10.46.0.0/16 10.200.0.0/15; do /usr/sbin/ip route replace \$\$prefix via $router_admin src $operator_src mtu 1450; done"

if ! "$vm" inspect "$router" >/dev/null 2>&1; then
  echo "SKIP: no fabric router in this topology"
  exit 0
fi

for file in fabric-router-frr.conf fabric-router-start.sh fabric-router-stitch-admin-vni.sh \
  dsx-fabric-router.service; do
  "$vm" cp "$assets/$file" "$router:/tmp/$file"
done
# The DPF data hall's tenant VNI gateways (fabric-router-tenant-gateways.py, on a timer).
for file in fabric-router-tenant-gateways.py dsx-fabric-router-gateways.service dsx-fabric-router-gateways.timer; do
  "$vm" cp "$assets/$file" "$router:/tmp/$file"
done
# A rerun restarts the router only when its configuration changed.
# shellcheck disable=SC2016 # expanded by the router's shell
"$vm" shell "$router" -- sudo sh -c '
  set -eu
  changed=false
  put() {
    if ! cmp -s "/tmp/$1" "$2"; then
      install -m "$3" "/tmp/$1" "$2"
      changed=true
    fi
    rm -f "/tmp/$1"
  }
  install -d -m 0755 /etc/dsx-router
  put fabric-router-frr.conf /etc/dsx-router/frr.conf 0644
  put fabric-router-start.sh /etc/dsx-router/start.sh 0755
  put fabric-router-stitch-admin-vni.sh /etc/dsx-router/stitch-admin-vni.sh 0755
  put fabric-router-tenant-gateways.py /etc/dsx-router/tenant-gateways.py 0755
  put dsx-fabric-router.service /etc/systemd/system/dsx-fabric-router.service 0644
  put dsx-fabric-router-gateways.service /etc/systemd/system/dsx-fabric-router-gateways.service 0644
  put dsx-fabric-router-gateways.timer /etc/systemd/system/dsx-fabric-router-gateways.timer 0644
  podman image exists localhost/nico/nico-local-router:nico-local
  systemctl daemon-reload
  systemctl enable --quiet dsx-fabric-router.service
  if $changed || ! systemctl is-active --quiet dsx-fabric-router.service; then
    systemctl restart dsx-fabric-router.service
  fi' 2>&1 | LC_ALL=C tr -cd '\11\12\40-\176'
"$vm" shell "$router" -- sudo systemctl enable --now --quiet dsx-fabric-router-gateways.timer 2>&1 |
  LC_ALL=C tr -cd '\11\12\40-\176'

for attempt in {1..30}; do
  if "$vm" shell "$router" -- sudo podman exec nico-local-router \
      vtysh -c 'show bgp vrf services ipv4 unicast' 2>/dev/null | grep -q '0\.0\.0\.0/0'; then
    break
  fi
  ((attempt < 30)) || { echo "fabric router did not start FRR" >&2; exit 1; }
  sleep 5
done

# The router's site-admin leg lives in its services VRF; tenants use DANTE's 1450-byte EVPN MTU.
temporary=$(mktemp)
trap 'rm -f -- "$temporary"' EXIT
cat >"$temporary" <<EOF
[Unit]
Description=DSX site tenant prefixes via the fabric router
After=network-online.target

[Service]
Type=simple
RemainAfterExit=yes
# The site-admin bridge appears when vmctl exports it; retry until the next hop is on-link.
ExecStart=/bin/sh -c 'for prefix in ${tenant_prefixes[*]}; do until /usr/sbin/ip route replace \$\$prefix via $router_admin mtu 1450; do sleep 5; done; done$route_extra'

[Install]
WantedBy=multi-user.target
EOF
sudo -n install -m 0644 "$temporary" "$route_unit"
sudo -n systemctl daemon-reload
sudo -n systemctl enable --quiet "$(basename "$route_unit")"
sudo -n systemctl restart "$(basename "$route_unit")"
for prefix in "${tenant_prefixes[@]}"; do
  for attempt in {1..15}; do
    ip route show "$prefix" | grep -q "via $router_admin .*mtu 1450" && break
    ((attempt < 15)) || { echo "tenant route $prefix via $router_admin is missing" >&2; exit 1; }
    sleep 1
  done
done
# The router can still be bringing up its admin interface; give it up to two minutes.
for attempt in {1..60}; do
  ping -c 1 -W 2 "$router_admin" >/dev/null && break
  ((attempt < 60)) || { echo "fabric router $router_admin is unreachable" >&2; exit 1; }
done
echo PASS
