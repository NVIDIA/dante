#!/bin/sh
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

set -eu
: "${VM_BIN:?VM_BIN is required}"
: "${VM_STATE_DIR:?VM_STATE_DIR is required}"
KUBECTL_BIN=${KUBECTL_BIN:-/snap/microk8s/current/kubectl}
KUBECONFIG=${KUBECONFIG:-$HOME/.kube/config}
kube() { KUBE_FEATURE_WatchListClient=false "$KUBECTL_BIN" --kubeconfig "$KUBECONFIG" "$@"; }
# Host-side root operations must work on targets without passwordless sudo:
# use the caller-provided SUDO_PASSWORD (the same contract export-networks.sh
# and the nico_vm install scripts already follow) and fall back to sudo -n.
run_sudo() {
  if [ -n "${SUDO_PASSWORD:-}" ]; then
    printf '%s\n' "$SUDO_PASSWORD" | sudo -S -p '' -- "$@"
  else
    sudo -n -- "$@"
  fi
}
kube -n nico-system rollout status deployment/nico-local-router --timeout=120s
container=$(kube -n nico-system get pods -l app.kubernetes.io/name=nico-local-router -o json |
  jq -er '[.items[] | select(.status.phase == "Running") | .status.containerStatuses[] | select(.name == "router" and .ready)] | last | .containerID | sub("^containerd://"; "")')
pid=$(run_sudo microk8s ctr --namespace k8s.io tasks list | awk -v container="$container" '$1 == container { print $2 }')
for number in ${NICO_LOCAL_HOST_NUMBERS:?NICO_LOCAL_HOST_NUMBERS is required}; do
  case "$number" in *[!0-9]*|'') exit 2 ;; esac
  projection=$("$VM_BIN" --state-dir "$VM_STATE_DIR" shell "nico-local-dpu-$number" -- sudo -n cat /var/lib/nico-hardware-shim/state.json)
  vni=$(printf '%s' "$projection" | jq -er 'select((.vrf // "") == "") | .vni | select(. > 0 and . <= 16777215)')
  vlan=$(run_sudo nsenter -t "$pid" -n bridge -j vlan tunnelshow dev vxlan-evpn |
    jq -r --argjson vni "$vni" '[.[].tunnels[] | select(.tunid == $vni) | .vlan] | first // empty')
  vlan=${vlan:-$((100 + number))}
  remote="10.120.0.$((20 + number))"
  host_link="nico-a$number"
  router_link="nico-r$number"
  run_sudo nsenter -t "$pid" -n bridge vlan add dev br-evpn vid "$vlan" self
  run_sudo nsenter -t "$pid" -n bridge vlan add dev vxlan-evpn vid "$vlan"
  if ! run_sudo nsenter -t "$pid" -n bridge -j vni show dev vxlan-evpn |
    jq -e --argjson vni "$vni" 'any(.[].vnis[]; .vni == $vni)' >/dev/null; then
    run_sudo nsenter -t "$pid" -n bridge vni add dev vxlan-evpn vni "$vni"
  fi
  if ! run_sudo nsenter -t "$pid" -n bridge -j vlan tunnelshow dev vxlan-evpn |
    jq -e --argjson vlan "$vlan" --argjson vni "$vni" 'any(.[].tunnels[]; .vlan == $vlan and .tunid == $vni)' >/dev/null; then
    run_sudo nsenter -t "$pid" -n bridge vlan add dev vxlan-evpn vid "$vlan" tunnel_info id "$vni"
  fi
  if ! run_sudo nsenter -t "$pid" -n bridge -j fdb show dev vxlan-evpn |
    jq -e --arg remote "$remote" --argjson vni "$vni" 'any(.[]; .mac == "00:00:00:00:00:00" and .dst == $remote and .src_vni == $vni and .vni == $vni)' >/dev/null; then
    run_sudo nsenter -t "$pid" -n bridge fdb append 00:00:00:00:00:00 dev vxlan-evpn dst "$remote" src_vni "$vni" vni "$vni" self permanent
  fi
  # Multiple DPUs share the admin VNI. Reuse its existing uplink rather than
  # bridging the same two networks twice and creating a forwarding loop.
  existing_router_link=$(run_sudo nsenter -t "$pid" -n bridge -j vlan show |
    jq -r --argjson vlan "$vlan" '[.[] | select(.ifname | startswith("nico-r")) |
      select(any(.vlans[]; .vlan == $vlan and ((.flags // []) | index("PVID") != null))) |
      .ifname] | first // empty')
  if [ -n "$existing_router_link" ]; then
    printf 'Connected DPU %s admin VNI %s through existing uplink %s\n' "$number" "$vni" "$existing_router_link"
    continue
  fi
  if ! ip link show "$host_link" >/dev/null 2>&1; then
    run_sudo ip link add "$host_link" type veth peer name "$router_link"
    run_sudo ip link set "$host_link" master nico-vm-admin mtu 1450 up
    run_sudo ip link set "$router_link" netns "$pid"
  fi
  run_sudo nsenter -t "$pid" -n ip link set "$router_link" master br-evpn mtu 1450 up
  run_sudo nsenter -t "$pid" -n bridge vlan add dev "$router_link" vid "$vlan" pvid untagged
  printf 'Connected DPU %s admin VNI %s to the lab admin network\n' "$number" "$vni"
done
