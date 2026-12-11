#!/bin/bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
#
# rack-sim-up.sh DIR: run the dsx-site-stratum rack (InfraSim) on the data hall OOB network.
# Each device management interface is a macvlan with its own MAC in netns rack-sim, leases its address
# from the area's DHCP (relayed to the data hall NICo), and forwards its well-known ports to its
# InfraSim listener. Run as root on the outer host. DIR has rack.yaml, devices.json, udhcpc-rack.sh.
set -euo pipefail
dir=$(realpath "$1"); ns=rack-sim; image=${RACK_SIM_IMAGE:?RACK_SIM_IMAGE is required}
oob_gw=${RACK_SIM_OOB_GATEWAY:-10.45.1.1}
mkdir -p /run/rack-sim
# The dh-oob bridge lives in the vmctl network anchor that the gateway interface's veth peers into.
gw_if=$(ip -o -4 addr show | awk -v g="$oob_gw/" 'index($4, g) == 1 {print $2; exit}')
gw_idx=$(cat /sys/class/net/"$gw_if"/ifindex); peer_idx=$(cat /sys/class/net/"$gw_if"/iflink)
# Interface indexes are per namespace: the anchor is the one whose veth peer points back at gw_if.
anchor=""; bridge=""
for p in $(lsns -t net -n -o PID,COMMAND | awk '/_network-anchor/ {print $1}'); do
  # "N: name@ifM:" in the anchor: N is the peer's index there, M the gateway interface's index here.
  dev=$(nsenter -t "$p" -n ip -o link show | awk -F': ' -v i="$peer_idx" -v g="@if$gw_idx" \
    '$1 == i && substr($2, length($2) - length(g) + 1) == g {sub(/@.*/, "", $2); print $2}')
  [[ -n $dev ]] || continue
  anchor=$p; bridge=$(nsenter -t "$p" -n ip -o link show "$dev" | sed -n 's/.* master \([^ ]*\).*/\1/p'); break
done
[[ -n $anchor && -n $bridge ]] || { echo "no vmctl anchor bridge for $gw_if" >&2; exit 1; }
echo "dh-oob: gateway if $gw_if, anchor pid $anchor, bridge $bridge"
[[ ${RACK_SIM_DRY_RUN:-} ]] && exit 0
ip netns add $ns 2>/dev/null || true
ip netns exec $ns ip link set lo up
if ! ip netns exec $ns ip link show rs-up >/dev/null 2>&1; then
  ip link add rs-br type veth peer name rs-up
  ip link set rs-up netns $ns
  ip link set rs-br netns /proc/"$anchor"/ns/net
  nsenter -t "$anchor" -n ip link set rs-br master "$bridge" up
fi
ip netns exec $ns ip link set rs-up up
for k in arp_ignore=1 arp_announce=2 rp_filter=0; do
  ip netns exec $ns sysctl -qw net.ipv4.conf.all.${k%=*}=${k#*=} net.ipv4.conf.default.${k%=*}=${k#*=}
done
ip netns exec $ns sysctl -qw net.ipv4.ip_unprivileged_port_start=0
# Interfaces and leases.
python3 - "$dir/devices.json" > /run/rack-sim/ifaces <<'P'
import json, sys
for d in json.load(open(sys.argv[1]))["devices"]:
    for i in d["interfaces"]:
        name = f"{'ps' if d['kind'] == 'power-shelf' else 'sw'}{d['index']}-{i['id']}"
        print(name, i["mac"], d["label"], " ".join(f"{k}:{v}" for k, v in i["ports"].items()))
P
while read -r name mac label ports; do
  ip netns exec $ns ip link show "$name" >/dev/null 2>&1 || \
    ip netns exec $ns ip link add link rs-up name "$name" address "$mac" type macvlan mode bridge
  ip netns exec $ns ip link set "$name" up
  pidf=/run/rack-sim/$name.udhcpc.pid
  if ! { [[ -f $pidf ]] && kill -0 "$(cat "$pidf")" 2>/dev/null; }; then
    ip netns exec $ns busybox udhcpc -i "$name" -s "$dir/udhcpc-rack.sh" -b -p "$pidf" -x "hostname:$label" -t 10 -T 3 >/dev/null 2>&1
  fi
done < /run/rack-sim/ifaces
# Every interface holds a lease before the device ports are mapped to its address.
for i in $(seq 90); do
  missing=0
  while read -r name _; do [[ -s /run/rack-sim/$name.ip ]] || missing=$((missing + 1)); done < /run/rack-sim/ifaces
  [[ $missing -eq 0 ]] && break
  sleep 2
done
[[ $missing -eq 0 ]] || { echo "$missing rack interface(s) have no DHCP lease" >&2; exit 1; }
# InfraSim in the namespace.
if ! podman container exists rack-sim; then
  # The image runs as uid 65532 and writes /state and /app/traces (canonical trace uploads); give it
  # writable volumes owned by that user (:U), as DANTE mounts /app/traces.
  # With nvos_password_expired, NVOS switches start with an expired factory admin password, as on hardware: an SSH
  # login as admin gets the password-change dialogue that RMS's factory-password recovery (NICo 2.5 and later)
  # answers. The variable has the image's name, as the Forge store variable in ds9-up.sh: both names are set.
  expired=()
  [[ ${RACK_SIM_NVOS_PASSWORD_EXPIRED:-false} != true ]] ||
    expired=(-e STRATUMSIM_NVOS_ADMIN_PASSWORD_EXPIRED=1 -e INFRASIM_NVOS_ADMIN_PASSWORD_EXPIRED=1)
  podman run -d --name rack-sim --network ns:/run/netns/$ns --restart=always "${expired[@]}" \
    -v rack-sim-state:/state:U -v rack-sim-traces:/app/traces:U "$image" >/dev/null
fi
for i in $(seq 60); do ip netns exec $ns curl -sf -o /dev/null http://127.0.0.1:8088/api/v1/datacenter && break; sleep 2; done
# Load the dataset unless InfraSim already runs its first power shelf (keeps `up` idempotent).
probe=$(grep -o '"lab-[a-z0-9-]*-ps-1"' "$dir/rack.json" | head -n 1 | tr -d '"')
[[ -n $probe ]] || { echo "no power shelf in $dir/rack.json" >&2; exit 1; }
# The shelves load as one of InfraSim's vendor Vera Rubin shelves, BMCs with no Systems. InfraSim's generic shelf has
# no Systems either, and NICo 2.4 does not ingest it. Off: the Delta shelf (PMC firmware 3.3.8), which NICo
# 2.4 and later ingest by its manufacturer. With lite_on_power_shelves: the Lite-On shelf (PMC firmware 2.3.4), which
# NICo 2.5 and later ingest.
shelf='"type": "vera-rubin-power-shelf-110kw"'
vendor='"type": "vera-rubin-power-shelf-110kw-delta", "firmware_version": "3.3.8"'
[[ ${RACK_SIM_LITE_ON_POWER_SHELVES:-false} != true ]] || vendor='"type": "vera-rubin-power-shelf-110kw-liteon", "firmware_version": "2.3.4"'
if ! ip netns exec $ns curl -sf http://127.0.0.1:8088/api/v1/simulators | grep -qF "$probe"; then
  sed "s/$shelf/$vendor/g" "$dir/rack.json" |
    ip netns exec $ns curl -sf -X POST -H 'Content-Type: application/json' --data-binary @- http://127.0.0.1:8088/api/v1/config/load >/dev/null ||
    { echo "InfraSim rejected the rack configuration (the Delta and Lite-On shelf types need InfraSim 15c39cfc or later: check infrasim_commit)" >&2; exit 1; }
fi
for label in $(awk '{print $3}' /run/rack-sim/ifaces | sort -u) lab-row-01-rpp; do
  ip netns exec $ns curl -s -o /dev/null -X POST http://127.0.0.1:8088/api/v1/simulators/$label/start || true
done
# Redfish identity adapter (see redfish-identity-proxy.py): device Redfish on :443 goes through it.
proxy_port=18443
if [[ ! -f /run/rack-sim/proxy.pem ]]; then
  openssl req -x509 -newkey rsa:2048 -nodes -days 3650 -subj "/CN=rack-sim-bmc" \
    -keyout /run/rack-sim/proxy.key -out /run/rack-sim/proxy.pem >/dev/null 2>&1
fi
if ! { [[ -f /run/rack-sim/proxy.pid ]] && kill -0 "$(cat /run/rack-sim/proxy.pid)" 2>/dev/null; }; then
  ip netns exec $ns python3 "$dir/redfish-identity-proxy.py" $proxy_port /run/rack-sim/ifaces /run/rack-sim \
    /run/rack-sim/proxy.pem /run/rack-sim/proxy.key >/run/rack-sim/proxy.log 2>&1 &
  echo $! > /run/rack-sim/proxy.pid
fi
# publish-rack.py reads every device's Redfish through the adapter as soon as `up` returns.
for _ in $(seq 30); do ip netns exec $ns ss -Hltn "sport = :$proxy_port" | grep -q . && break; sleep 1; done
ip netns exec $ns ss -Hltn "sport = :$proxy_port" | grep -q . ||
  { echo "Redfish identity adapter is not listening on :$proxy_port" >&2; cat /run/rack-sim/proxy.log >&2; exit 1; }
# Well-known ports on each device address go to that device's listener (Redfish via the adapter).
ip netns exec $ns iptables -t nat -N RACK_SIM 2>/dev/null || ip netns exec $ns iptables -t nat -F RACK_SIM
ip netns exec $ns iptables -t nat -C PREROUTING -j RACK_SIM 2>/dev/null || ip netns exec $ns iptables -t nat -A PREROUTING -j RACK_SIM
while read -r name mac label ports; do
  addr=$(cat /run/rack-sim/$name.ip 2>/dev/null || true)
  [[ -n $addr ]] || { echo "no lease yet: $name ($mac)"; continue; }
  for pp in $ports; do
    [[ $name == *-bmc && ${pp%%:*} == 443 ]] && pp=443:$proxy_port
    ip netns exec $ns iptables -t nat -A RACK_SIM -d "$addr" -p tcp --dport "${pp%%:*}" -j REDIRECT --to-ports "${pp##*:}"
  done
  echo "$name $mac $addr $label $ports"
done < /run/rack-sim/ifaces
