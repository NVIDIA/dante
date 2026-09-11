#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail

[[ ${1:-} == --apply ]] || {
  echo "usage: bash $0 --apply (SP15 only; updates router configuration and rolls PXE)" >&2
  exit 2
}
router=$(microk8s kubectl -n nico-system get configmap nico-local-router -o json)
jq -e '.data["frr.conf"] | contains("network 192.168.49.202/32")' <<< "$router" >/dev/null
jq -e '.data["start.sh"] | contains("ip route replace table 10050100 192.168.49.202/32 dev bmcadmin")' <<< "$router" >/dev/null
patch=$(jq '{data: {
  "frr.conf": (.data["frr.conf"] | if contains("network 192.168.49.203/32") then . else sub("network 192.168.49.202/32"; "network 192.168.49.202/32\n  network 192.168.49.203/32") end),
  "start.sh": (.data["start.sh"] | if contains("192.168.49.203/32") then . else sub("ip route replace table 10050100 192.168.49.202/32 dev bmcadmin"; "ip route replace table 10050100 192.168.49.202/32 dev bmcadmin\nip route replace table 10050100 192.168.49.203/32 dev bmcadmin") end)
}}' <<< "$router")
microk8s kubectl -n nico-system patch configmap nico-local-router --type=merge -p "$patch"
microk8s kubectl -n nico-system exec deployment/nico-local-router -- ip route replace table 10050100 192.168.49.203/32 dev bmcadmin
microk8s kubectl -n nico-system exec deployment/nico-local-router -- vtysh -c 'configure terminal' -c 'router bgp 4266030000 vrf services' -c 'address-family ipv4 unicast' -c 'network 192.168.49.203/32'

deployment=$(microk8s kubectl -n nico-system get deployment nico-pxe -o json)
jq -e '[.spec.template.spec.initContainers[] | select(.name == "nico-local-tenant-routes")] | length == 1' <<< "$deployment" >/dev/null
patch=$(jq '[.spec.template.spec.initContainers|to_entries[]|select(.value.name=="nico-local-tenant-routes")|{
  op:"replace",path:("/spec/template/spec/initContainers/"+(.key|tostring)+"/command/2"),
  value:(.value.command[2] | if contains("7.243.100.0/25") then . else .+"; ip route replace 7.243.100.0/25 via 192.168.49.254 dev bmcadmin mtu 1450" end)
}]' <<< "$deployment")
microk8s kubectl -n nico-system patch deployment nico-pxe --type=json -p "$patch"
microk8s kubectl -n nico-system rollout status deployment/nico-pxe --timeout=180s
echo 'PASS: router advertises the LL controller; PXE has a tenant return route'
echo 'The controller attachment and route are Helm values in dh-values.json.'
