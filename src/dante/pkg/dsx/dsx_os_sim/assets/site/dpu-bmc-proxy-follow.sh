#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
#
# Keep the DPU BMC proxy and its DNAT on each BMC's current address, which it leases from NICo at ingest
# (dsx-dpu-bmc-proxy-follow.timer). Only an address the outer host sees at the BMC's MAC is followed.
set -Eeuo pipefail

readonly config=${1:?usage: dpu-bmc-proxy-follow.sh CONFIG}
readonly vm=${VM_BIN:-${DSX_SITE_OPERATOR_HOME:-$HOME}/vm}

changed=0
while read -r name address listen mac; do
  current=$("$vm" shell "$name" -- ip -4 -o address show scope global 2>/dev/null </dev/null |
    awk '{sub(/\/.*/, "", $4); print $4; exit}') || continue
  # A BMC stays on its listener's OOB network (dh-oob 10.45.1.0/24 or site-oob 10.44.1.0/24).
  listen_address=${listen%%:*}
  [[ $current =~ ^10\.4[45]\.1\.[0-9]{1,3}$ && ${current%.*} == "${listen_address%.*}" ]] || continue
  ping -c 1 -W 1 "$current" >/dev/null 2>&1 || true
  seen=$(ip neigh show "$current" | awk '{for (i = 1; i < NF; i++) if ($i == "lladdr") {print tolower($(i + 1)); exit}}')
  if [[ $seen != "${mac,,}" ]]; then
    echo "$name: $current is at ${seen:-no MAC}, not $mac; left as is" >&2
    continue
  fi
  rule=(-d "$current/32" -p tcp --dport 443 -j DNAT --to-destination "$listen")
  sudo iptables -t nat -C PREROUTING "${rule[@]}" >/dev/null 2>&1 || sudo iptables -t nat -A PREROUTING "${rule[@]}"
  # Drop the DNAT for addresses this BMC no longer holds.
  stale=$(sudo iptables -t nat -S PREROUTING | grep -F -- "--to-destination $listen" | grep -vF -- "-d $current/32" || true)
  while read -r _ chain spec; do
    [[ -n $chain ]] || continue
    read -ra spec <<<"$spec"
    sudo iptables -t nat -D "$chain" "${spec[@]}"
  done <<<"$stale"
  if [[ $current != "$address" ]]; then
    python3 - "$config" "$name" "$current" <<'PY'
import json, os, sys

path, name, address = sys.argv[1:]
with open(path, encoding="utf-8") as handle:
    document = json.load(handle)
for bmc in document["bmcs"]:
    if bmc["name"] == name:
        bmc["address"] = address
pending = path + ".pending"
with open(pending, "w", encoding="utf-8") as handle:
    json.dump(document, handle, indent=2)
os.chmod(pending, 0o600)
os.replace(pending, path)
PY
    echo "$name: $address -> $current"
    changed=1
  fi
done < <(python3 -c 'import json, sys
for bmc in json.load(open(sys.argv[1]))["bmcs"]:
    print(bmc["name"], bmc["address"], bmc["listen"], bmc["mac"])' "$config")
if (( changed )); then
  sudo systemctl restart dsx-dpu-bmc-proxy.service
fi
