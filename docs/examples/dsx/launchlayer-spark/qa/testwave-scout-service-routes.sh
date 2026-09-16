#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail

# Reach the lab DNS/API relay through the existing services VRF.
microk8s kubectl exec -n nico-system deployment/nico-local-router -- \
  ip route replace table 10050100 192.168.49.1/32 dev bmcadmin
microk8s kubectl exec -n nico-system deployment/nico-local-router -- \
  ip route replace table 10050100 192.168.50.1/32 via 192.168.49.1 dev bmcadmin
microk8s kubectl exec -n nico-system deployment/nico-local-router -- \
  vtysh -c 'configure terminal' -c 'router bgp 4266030000 vrf services' \
  -c 'address-family ipv4 unicast' -c 'network 192.168.49.1/32' -c 'network 192.168.50.1/32'

microk8s kubectl get configmap nico-local-router -n nico-system -o json |
  jq '.data["frr.conf"] |= (if contains("  network 192.168.49.1/32") then . else sub("  network 192.168.49.202/32"; "  network 192.168.49.1/32\n  network 192.168.50.1/32\n  network 192.168.49.202/32") end) |
      .data["start.sh"] |= (if contains("ip route replace table 10050100 192.168.49.1/32 dev bmcadmin") then . else sub("ip route replace table 10050100 192.168.49.202/32 dev bmcadmin"; "ip route replace table 10050100 192.168.49.1/32 dev bmcadmin\nip route replace table 10050100 192.168.50.1/32 via 192.168.49.1 dev bmcadmin\nip route replace table 10050100 192.168.49.202/32 dev bmcadmin") end)' |
  microk8s kubectl apply -f -

# Return traffic for the existing LL tenant pool must use the lab router.
microk8s kubectl patch deployment nico-local-dhcp-relay -n nico-system --type=strategic -p \
  '{"spec":{"template":{"spec":{"initContainers":[{"name":"management-routing","command":["sh","-ec","sysctl -w net.ipv4.ip_forward=1; ip route replace 7.243.100.0/25 via 192.168.49.254 dev bmcadmin"]}]}}}}'
microk8s kubectl rollout status deployment/nico-local-dhcp-relay -n nico-system --timeout=120s
