#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
#
# DSX ingest step (DANTE configure-admin-fabric.sh): once NICo has pushed a DPU its admin network,
# bridge that L2 admin VNI into the area's admin network on the fabric router, so the host behind
# the DPU reaches NICo during discovery. The router replays the stitch after it restarts.
# The DHS and data hall DPUs are DPF's: HBN serves the CSC and data hall NICos' admin networks, routed through the
# fabric router, so no admin VNI is stitched.
set -Eeuo pipefail

readonly vm=${DSX_SITE_OPERATOR_HOME:-$HOME}/vm
readonly router=site-router
case ${1:-} in
  *) echo "$0: every NICo-managed DPU is DPF's" >&2; exit 2 ;;
esac
readonly dpu=$1

remote=$("$vm" inspect "$dpu" | python3 -c '
import json, sys
address = json.load(sys.stdin)["env"]["DPU_FABRIC_ADDRESS"]
print(address.split("/")[0])')
[[ $remote =~ ^10\.120\.0\.[0-9]{1,3}$ ]] || { echo "unexpected fabric address for $dpu: $remote" >&2; exit 1; }
# The shim's projection names the admin network as a VNI without a VRF.
vni=$("$vm" shell "$dpu" -- sudo cat /var/lib/nico-hardware-shim/state.json | python3 -c '
import json, sys
projection = json.load(sys.stdin) or {}
vni = projection.get("vni")
if projection.get("vrf") or not isinstance(vni, int) or not 0 < vni <= 16777215:
    sys.exit("the DPU carries no admin L2 VNI (tenant VRF or no NICo network config yet)")
print(vni)')

# shellcheck disable=SC2016 # expanded by the router's shell
printf '%s %s %s %s\n' "$vni" "$remote" "$vlan" "$admin_bridge" |
  "$vm" shell "$router" -- sudo sh -c '
    set -eu
    IFS=" " read -r vni remote vlan admin_bridge
    /etc/dsx-router/stitch-admin-vni.sh "$vni" "$remote" "$vlan" "$admin_bridge"
    record=/etc/dsx-router/admin-vnis
    touch "$record"
    { grep -v " $vlan $admin_bridge\$" "$record" || true; printf "%s %s %s %s\n" "$vni" "$remote" "$vlan" "$admin_bridge"; } >"$record.new"
    mv -f "$record.new" "$record"' | LC_ALL=C tr -cd '\11\12\40-\176'
