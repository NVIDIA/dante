#!/bin/bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
#
# ds9-up.sh STEP DIR: run the DS9 racks (InfraSim) on the data hall's ds9-oob and ds9-host networks, next to the
# dsx-rack-01 rack (rack-sim-up.sh). Run as root on the outer host. DIR has ds9.yaml (the Stratum fixture),
# devices.json (gen-ds9-subset.py manifest), gen-ds9-subset.py, ds9-addr.py and ds9-routes.py.
# BMCs and NVOS have fixed ds9-oob addresses that no interface holds (DANTE's InfraSim dataset design): InfraSim
# serves each device on its own port of one upstream address, and the data hall reaches them through the DS9 BMC router
# (ds9-bmc-router.py), which maps each address to its port: in the data hall cluster for NICo (BMC_PROXY), and here
# for everything that connects to the addresses themselves (RMS: Redfish, NVOS SSH/NVUE/NMX-C/gNMI; the bridge step).
# Steps (each idempotent; `up` runs gw, net, static, upstream, sim, load, routes, bridge):
#   gw      the gateways of ds9-host (10.47.0.1/22, next to dh-admin's 10.45.0.1) and ds9-oob (10.48.0.1/21, next to
#           dh-oob's 10.45.1.1) on this host's data hall links; NICo's site config routes both segments here
#   net     netns ds9 with one veth into the dh-oob bridge and one into the dh-admin bridge, one macvlan per compute
#           tray boot NIC (ds9-host) with its manifest MAC
#   static  each interface's fixed address (ds9-addr.py; BMC and NVOS addresses are only written, for the DCIM and the
#           router) and a per-boot-NIC route table, so Scout's traffic leaves through its NIC
#   upstream  InfraSim's one ds9-oob address, $DS9_UPSTREAM (10.48.0.2), on the dh-oob veth, routed back via 10.48.0.1
#   sim     the InfraSim container ds9-sim (image DS9_SIM_IMAGE) in netns ds9
#   load    generate the InfraSim configuration and load it, unless it is loaded; DS9_SCOUT=1 regenerates it with
#           simulated Scout on every compute tray and reloads it (after NICo predicted the trays' hosts)
#   routes  the DS9 BMC router's routes ($run/routes.json: BMC address -> Redfish port, NVOS address -> NVOS ports) and
#           its self-signed TLS certificate ($run/router.pem, router.key)
#   bridge  DANTE's network bridge on the simulator side: this host routes every DS9 BMC and NVOS address to the one
#           next hop $DS9_UPSTREAM (one neighbor entry, not 1680), netns ds9 holds them as local addresses (ip route
#           local, no interface) and ds9-bmc-router.py --sidecar answers them by local destination (DS9_ROUTER_WORKERS)
#   down    remove the racks (netns, veths, InfraSim and its state, gateways)
set -euo pipefail
step=$1; dir=$(realpath "$2"); ns=ds9; run=/run/ds9-sim; api=http://127.0.0.1:8088; upstream=${DS9_UPSTREAM:-10.48.0.2}
mkdir -p $run
nsx() { ip netns exec $ns "$@"; }

# The data hall link that holds GATEWAY on this host, and the vmctl network anchor bridge its veth peers into.
host_link() { ip -o -4 addr show | awk -v g="$1/" 'index($4, g) == 1 {print $2; exit}'; }
anchor_bridge() {
  local gw_if gw_idx peer_idx p dev
  gw_if=$(host_link "$1"); [[ -n $gw_if ]] || { echo "no data hall link holds $1" >&2; return 1; }
  gw_idx=$(cat /sys/class/net/"$gw_if"/ifindex); peer_idx=$(cat /sys/class/net/"$gw_if"/iflink)
  # Interface indexes are per namespace: the anchor is the one whose veth peer points back at gw_if.
  for p in $(lsns -t net -n -o PID,COMMAND | awk '/_network-anchor/ {print $1}'); do
    dev=$(nsenter -t "$p" -n ip -o link show | awk -F': ' -v i="$peer_idx" -v g="@if$gw_idx" \
      '$1 == i && substr($2, length($2) - length(g) + 1) == g {sub(/@.*/, "", $2); print $2}')
    [[ -n $dev ]] || continue
    echo "$p $(nsenter -t "$p" -n ip -o link show "$dev" | sed -n 's/.* master \([^ ]*\).*/\1/p')"; return
  done
  echo "no vmctl anchor bridge for $1" >&2; return 1
}

ifaces() {
  python3 - "$dir/devices.json" > $run/ifaces <<'P'
import json, sys
for d in json.load(open(sys.argv[1]))["devices"]:
    for i in d["interfaces"]:
        print(i["name"], i["mac"], i["net"], d["label"], " ".join(f"{k}:{v}" for k, v in i["ports"].items()))
P
}

case $step in
up)
  for s in gw net static upstream sim load routes bridge; do bash "$0" $s "$dir"; done ;;
gw)
  for spec in 10.45.0.1:10.47.0.1/22 10.45.1.1:10.48.0.1/21; do
    link=$(host_link "${spec%%:*}"); [[ -n $link ]] || { echo "no data hall link holds ${spec%%:*}" >&2; exit 1; }
    ip -4 addr show dev "$link" | grep -q " ${spec#*:} " || ip addr add "${spec#*:}" dev "$link"
    echo "gateway ${spec#*:} on $link"
  done
  # ~2400 simulated management addresses sit on these links: the neighbor table's gc thresholds (kernel-global, the
  # initial network namespace's) need gc_thresh3 >= 16384, or neighbor entries churn and devices drop off.
  t3=$(cat /proc/sys/net/ipv4/neigh/default/gc_thresh3 2>/dev/null || echo unknown)
  if [[ $t3 =~ ^[0-9]+$ ]] && ((t3 < 16384)); then
    sysctl -qw net.ipv4.neigh.default.gc_thresh1=4096 net.ipv4.neigh.default.gc_thresh2=8192 \
      net.ipv4.neigh.default.gc_thresh3=16384 || echo "warning: neighbor gc_thresh3 is $t3 (set it to 16384 on the node)" >&2
  elif [[ $t3 == unknown ]]; then
    echo "warning: neighbor gc thresholds are the node's (not visible here): set gc_thresh3 >= 16384 on the node" >&2
  fi ;;
net)
  ip netns add $ns 2>/dev/null || true
  nsx ip link set lo up
  for spec in oob:10.45.1.1 admin:10.45.0.1; do
    net=${spec%%:*}; read -r anchor bridge < <(anchor_bridge "${spec#*:}")
    if ! nsx ip link show d9-$net >/dev/null 2>&1; then
      ip link add d9-$net-br type veth peer name d9-$net
      ip link set d9-$net netns $ns
      ip link set d9-$net-br netns /proc/"$anchor"/ns/net
      nsenter -t "$anchor" -n ip link set d9-$net-br master "$bridge" up
    fi
    nsx ip link set d9-$net up
  done
  for k in arp_ignore=1 arp_announce=2 rp_filter=0; do
    nsx sysctl -qw net.ipv4.conf.all.${k%=*}=${k#*=} net.ipv4.conf.default.${k%=*}=${k#*=}
  done
  nsx sysctl -qw net.ipv4.ip_unprivileged_port_start=0
  ifaces
  n=0
  while read -r name mac net label ports; do
    # Only the boot NICs are interfaces (Scout reaches NICo from them). A BMC or NVOS address on its own macvlan does
    # not scale: at 42 racks most of 1680 macvlans on one parent never answered the gateway's broadcast ARP.
    [[ $net == admin ]] || continue
    nsx ip link show "$name" >/dev/null 2>&1 || nsx ip link add link d9-$net name "$name" address "$mac" type macvlan mode bridge
    nsx ip link set "$name" up; n=$((n + 1))
  done < $run/ifaces
  echo "interfaces: $(wc -l < $run/ifaces) ($n boot NICs)" ;;
static)
  python3 "$dir/ds9-addr.py" "$dir/devices.json" $run
  n=0; line=0
  while read -r name mac net label ports; do
    line=$((line + 1)); addr=$(cat $run/$name.ip)
    [[ $net == admin ]] || continue
    case $addr in
      10.47.*) len=22 gw=10.47.0.1 tb=$((4000 + line)) ;;
      *) echo "unexpected address $addr for $name" >&2; exit 1 ;;
    esac
    nsx ip -4 addr show dev "$name" | grep -q " $addr/$len " || nsx ip addr add "$addr/$len" dev "$name"
    nsx ip route replace default via $gw dev "$name" table $tb
    nsx ip route replace ${gw%.1}.0/$len dev "$name" scope link src "$addr" table $tb
    # This iproute has no `ip rule show from ADDR`: match the address exactly.
    nsx ip rule </dev/null | awk -v a="$addr" '$2 == "from" && $3 == a {f = 1} END {exit !f}' ||
      nsx ip rule add from "$addr" lookup $tb
    n=$((n + 1))
  done < $run/ifaces
  echo "fixed addresses applied: $n" ;;
upstream)
  # InfraSim's listeners bind 0.0.0.0 in netns ds9: this one address on the dh-oob veth serves every device's port.
  # Replies to the data hall (pods, nodes) leave via the ds9-oob gateway (the netns has no default route).
  # Table 3999: the boot NICs' per-source tables are 4000 + their ifaces line.
  nsx ip -4 addr show dev d9-oob | grep -q " $upstream/21 " || nsx ip addr add "$upstream/21" dev d9-oob
  nsx ip route replace default via 10.48.0.1 dev d9-oob table 3999
  nsx ip rule </dev/null | awk -v a="$upstream" '$2 == "from" && $3 == a {f = 1} END {exit !f}' ||
    nsx ip rule add from "$upstream" lookup 3999 pref 100
  echo "upstream $upstream" ;;
sim)
  if ! podman container exists ds9-sim; then
    # The image runs as uid 65532 and writes /state, /app/traces and the Forge session store: writable volumes (:U).
    # The Forge store variable has the image's name: STRATUMSIM_ before InfraSim's rename, INFRASIM_ after it.
    podman volume exists ds9-forge || podman volume create ds9-forge >/dev/null
    # With nvos_password_expired, NVOS switches start with an expired factory admin password (see rack-sim-up.sh).
    expired=()
    [[ ${DS9_SIM_NVOS_PASSWORD_EXPIRED:-false} != true ]] ||
      expired=(-e STRATUMSIM_NVOS_ADMIN_PASSWORD_EXPIRED=1 -e INFRASIM_NVOS_ADMIN_PASSWORD_EXPIRED=1)
    podman run -d --name ds9-sim --network ns:/run/netns/$ns --restart=always "${expired[@]}" \
      -e STRATUMSIM_FORGE_STATE_DIR=/forge -e INFRASIM_FORGE_STATE_DIR=/forge \
      -v ds9-state:/state:U -v ds9-traces:/app/traces:U -v ds9-forge:/forge:U "${DS9_SIM_IMAGE:?DS9_SIM_IMAGE is required}" >/dev/null
    chmod 0700 "$(podman volume inspect ds9-forge --format '{{.Mountpoint}}')"
  fi
  for _ in $(seq 60); do nsx curl -sf -o /dev/null $api/api/v1/datacenter && break; sleep 2; done
  nsx curl -sf -o /dev/null $api/api/v1/datacenter || { echo "ds9-sim API is not up" >&2; exit 1; } ;;
load)
  scout=(); [[ ${DS9_SCOUT:-} == 1 ]] && scout=(--scout)
  # The power shelves load as InfraSim's Delta shelf, or with lite_on_power_shelves its Lite-On shelf (gen-ds9-subset.py).
  shelves=(); [[ ${DS9_SIM_LITE_ON_POWER_SHELVES:-false} != true ]] || shelves=(--lite-on-shelves)
  # The first compute tray answers when the racks are loaded: `up` keeps them (and their power and BIOS state).
  probe=$(python3 -c 'import json,sys; print(next(d["label"] for d in json.load(open(sys.argv[1]))["devices"] if d["kind"] == "compute"))' "$dir/devices.json")
  if [[ ${#scout[@]} -eq 0 ]] && nsx curl -sf $api/api/v1/simulators | grep -qF "\"$probe\""; then
    echo "DS9 racks already loaded"; exit 0
  fi
  python3 "$dir/gen-ds9-subset.py" config "$dir/ds9.yaml" "$dir/devices.json" $run $run/ds9.json "${scout[@]}" "${shelves[@]}"
  # A load replaces every rack simulator (1428 at 42 racks); with Scout on enrolled trays it outlasts InfraSim's
  # default 60 s API request timeout, which aborts it partway (HTTP 408, part of the racks reloaded). DANTE sets the
  # fleet submission deadline the same way before its load (nico_factory/scout.go, timeout_seconds default 1800).
  code=$(nsx curl -sS -o /dev/null -w '%{http_code}' -X PUT -H 'Content-Type: application/json' \
    -d "{\"http_api_request_timeout_secs\": 1800}" $api/api/v1/settings)
  [[ $code == 200 ]] || { echo "InfraSim settings (API request timeout): HTTP $code" >&2; exit 1; }
  code=$(nsx curl -sS -X POST -H 'Content-Type: application/json' --data-binary @$run/ds9.json $api/api/v1/config/load \
    -o $run/load.out -w '%{http_code}')
  [[ $code == 200 ]] || { echo "InfraSim config load: HTTP $code" >&2; head -c 2000 $run/load.out >&2; exit 1; }
  for label in $(python3 -c 'import json,sys; [print(e["label"]) for e in json.load(open(sys.argv[1]))["equipment"]]' $run/ds9.json); do
    nsx curl -s -o /dev/null -X POST $api/api/v1/simulators/$label/start || true
  done
  echo "DS9 racks loaded (scout ${DS9_SCOUT:-0})" ;;
routes)
  python3 "$dir/ds9-routes.py" $run/ifaces $run "$upstream" > $run/routes.json.new && mv $run/routes.json.new $run/routes.json
  if [[ ! -f $run/router.pem ]]; then
    (umask 077; openssl req -x509 -newkey rsa:2048 -nodes -days 3650 -subj "/CN=ds9-bmc-router" \
      -keyout $run/router.key -out $run/router.pem >/dev/null 2>&1)
  fi
  python3 -c 'import json,sys; r=json.load(open(sys.argv[1])); print("routes: %d BMCs, %d NVOS" % (len(r["bmcs"]), len(r["relays"])))' \
    $run/routes.json ;;
bridge)
  link=$(host_link 10.45.1.1); [[ -n $link ]] || { echo "no data hall link holds 10.45.1.1" >&2; exit 1; }
  python3 -c 'import json,sys; r=json.load(open(sys.argv[1])); print("\n".join([*r["bmcs"], *r["relays"]]))' \
    $run/routes.json > $run/addrs
  sed "s|.*|route replace &/32 via $upstream dev $link|" $run/addrs | ip -batch -
  sed "s|.*|route replace local &/32 dev lo|" $run/addrs | nsx ip -batch -
  # Replies from the DS9 addresses leave via the ds9-oob gateway, as the upstream's do.
  nsx ip rule </dev/null | awk '$2 == "from" && $3 == "10.48.0.0/21" {f = 1} END {exit !f}' ||
    nsx ip rule add from 10.48.0.0/21 lookup 3999 pref 101
  if ! { [[ -f $run/bridge.pgid ]] && kill -0 -- -"$(cat $run/bridge.pgid)" 2>/dev/null; }; then
    DS9_ROUTER_WORKERS=${DS9_ROUTER_WORKERS:-4} setsid ip netns exec $ns python3 "$dir/ds9-bmc-router.py" --sidecar \
      --routes $run/routes.json --certificate $run/router.pem --key $run/router.key >>$run/bridge.log 2>&1 &
    echo $! > $run/bridge.pgid
  fi
  for _ in $(seq 30); do nsx ss -Hltn "sport = :443" | grep -q . && break; sleep 1; done
  nsx ss -Hltn "sport = :443" | grep -q . || { echo "DS9 bridge is not listening on :443" >&2; exit 1; }
  echo "bridge: $(wc -l < $run/addrs) addresses via $upstream on $link" ;;
down)
  # The bridge (and an older bundle's per-address Redfish proxy).
  for f in bridge proxy; do [[ -f $run/$f.pgid ]] && kill -- -"$(cat $run/$f.pgid)" 2>/dev/null || true; done
  [[ -f $run/addrs ]] && sed "s|.*|route del &/32|" $run/addrs | ip -force -batch - 2>/dev/null || true
  podman rm -f ds9-sim >/dev/null 2>&1 || true
  podman volume rm -f ds9-state ds9-traces ds9-forge >/dev/null 2>&1 || true
  for p in $(lsns -t net -n -o PID,COMMAND | awk '/_network-anchor/ {print $1}'); do
    nsenter -t "$p" -n ip link del d9-oob-br 2>/dev/null || true; nsenter -t "$p" -n ip link del d9-admin-br 2>/dev/null || true
  done
  ip netns del $ns 2>/dev/null || true
  for spec in 10.45.0.1:10.47.0.1/22 10.45.1.1:10.48.0.1/21; do
    link=$(host_link "${spec%%:*}"); [[ -z $link ]] || ip addr del "${spec#*:}" dev "$link" 2>/dev/null || true
  done
  rm -rf $run
  echo "DS9 racks removed" ;;
*) echo "usage: ds9-up.sh up|gw|net|static|upstream|sim|load|routes|bridge|down DIR" >&2; exit 2 ;;
esac
