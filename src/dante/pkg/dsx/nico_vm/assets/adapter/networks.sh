#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail
phase=${1:?}
owner=dante-nico-dpf:$DANTE_DPF_RUNTIME
adopt_empty_bridge() {
  [[ ${DANTE_DPF_BRIDGE_POLICY:-reject} == adopt-empty ]] || return 1
  ip -d -j link show dev "$bridge" | jq -e 'length == 1 and .[0].linkinfo.info_kind == "bridge" and .[0].mtu == 1500 and ((.[0].ifalias // "") == "")' >/dev/null || return 1
  ip -j link show master "$bridge" | jq -e 'length == 0' >/dev/null || return 1
  ip -j address show dev "$bridge" | jq -e 'all(.[].addr_info[]; .scope == "link" and .family == "inet6")' >/dev/null || return 1
}
allow_bridge_forwarding() {
  # Docker can set FORWARD to DROP while bridge netfilter is enabled.
  # Permit only traffic entering and leaving this verified, owned lab bridge.
  if ! sudo -n iptables -w -C FORWARD -i "$bridge" -o "$bridge" -m comment --comment "$owner" -j ACCEPT 2>/dev/null; then
    sudo -n iptables -w -I FORWARD 1 -i "$bridge" -o "$bridge" -m comment --comment "$owner" -j ACCEPT
  fi
}
# vm inspect returns a network before export and an export view afterwards.
# Parse both views explicitly and reject absent IDs before comparing them.
network_id='if (.network | type) == "object" then .network.id else .network_id end | select(type == "string" and length > 0)'
for mapping in admin:nico-vm-admin oob-underlay:nico-vm-oob fabric:nico-vm-fabric; do
  network=nico-local-dpf-${mapping%%:*}
  bridge=${mapping#*:}
  record=$DANTE_DPF_RUNTIME/networks/$network.json
  if [[ $phase == prepare ]]; then
    adopt=false
    if [[ ! -f $record ]]; then
      if "$VM_BIN" --state-dir "$VM_STATE_DIR" network inspect "$network" >/dev/null 2>&1; then
        echo "refusing pre-existing unowned DPF network/bridge: $network / $bridge" >&2; exit 1
      fi
      if ip link show dev "$bridge" >/dev/null 2>&1; then
        adopt_empty_bridge || { echo "refusing pre-existing non-adoptable DPF bridge: $bridge" >&2; exit 1; }
        adopt=true
      fi
      "$VM_BIN" --state-dir "$VM_STATE_DIR" network create --mtu 1500 "$network"
      "$VM_BIN" --state-dir "$VM_STATE_DIR" network inspect --format json "$network" >"$record"
    fi
    current=$("$VM_BIN" --state-dir "$VM_STATE_DIR" network inspect --format json "$network")
    recorded_id=$(jq -er "$network_id" "$record")
    current_id=$(jq -er "$network_id" <<<"$current")
    [[ $recorded_id == "$current_id" ]] || { echo "DPF network identity changed: $network" >&2; exit 1; }
    if ip link show dev "$bridge" >/dev/null 2>&1; then
      if [[ $adopt == true ]]; then
        adopt_empty_bridge || { echo "DPF bridge changed before adoption: $bridge" >&2; exit 1; }
        sudo -n ip link set dev "$bridge" alias "$owner"
      fi
      ip -j link show dev "$bridge" | jq -e --arg owner "$owner" '.[0].ifalias == $owner' >/dev/null || { echo "DPF bridge ownership changed: $bridge" >&2; exit 1; }
    else
      sudo -n ip link add name "$bridge" type bridge
      sudo -n ip link set dev "$bridge" alias "$owner"
    fi
    export_json=$(sudo -n "$VM_BIN" --state-dir "$VM_STATE_DIR" network export --format json "$network")
    host_interface=$(jq -er '.host_interface' <<<"$export_json")
    sudo -n ip link set dev "$bridge" mtu 1500 up
    sudo -n ip link set dev "$host_interface" master "$bridge"
    case $bridge in
      nico-vm-admin) sudo -n ip address replace 192.168.49.250/24 dev "$bridge" ;;
      nico-vm-oob) sudo -n ip address replace 192.168.50.250/24 dev "$bridge" ;;
    esac
    allow_bridge_forwarding
  elif [[ $phase == verify ]]; then
    current=$("$VM_BIN" --state-dir "$VM_STATE_DIR" network inspect --format json "$network")
    recorded_id=$(jq -er "$network_id" "$record")
    current_id=$(jq -er "$network_id" <<<"$current")
    [[ $recorded_id == "$current_id" ]] || { echo "DPF network identity changed: $network" >&2; exit 1; }
    ip -j link show dev "$bridge" | jq -e --arg owner "$owner" '.[0].ifalias == $owner' >/dev/null || { echo "DPF bridge ownership changed: $bridge" >&2; exit 1; }
    allow_bridge_forwarding
  elif [[ $phase == destroy ]]; then
    [[ -f $record ]] || continue
    [[ ! -f $record.detached ]] || continue
    if current=$("$VM_BIN" --state-dir "$VM_STATE_DIR" network inspect --format json "$network" 2>/dev/null); then
      recorded_id=$(jq -er "$network_id" "$record")
      current_id=$(jq -er "$network_id" <<<"$current")
      [[ $recorded_id == "$current_id" ]] || { echo "refusing to remove replaced DPF network: $network" >&2; exit 1; }
    else
      echo "recorded DPF network is missing or cannot be inspected: $network" >&2; exit 1
    fi
    if ip link show dev "$bridge" >/dev/null 2>&1; then
      ip -j link show dev "$bridge" | jq -e --arg owner "$owner" '.[0].ifalias == $owner' >/dev/null || { echo "refusing to remove changed DPF bridge: $bridge" >&2; exit 1; }
      # A failed export can leave our bridge beside an unexported network.
      # Only the export view has a string-valued network field.
      if jq -e '(.network | type) == "string"' <<<"$current" >/dev/null; then
        sudo -n "$VM_BIN" --state-dir "$VM_STATE_DIR" network unexport "$network"
      fi
      sudo -n ip link delete dev "$bridge" type bridge
    fi
    if sudo -n iptables -w -C FORWARD -i "$bridge" -o "$bridge" -m comment --comment "$owner" -j ACCEPT 2>/dev/null; then
      sudo -n iptables -w -D FORWARD -i "$bridge" -o "$bridge" -m comment --comment "$owner" -j ACCEPT
    fi
    "$VM_BIN" --state-dir "$VM_STATE_DIR" network destroy "$recorded_id"
    touch "$record.detached"
  else
    exit 2
  fi
done
