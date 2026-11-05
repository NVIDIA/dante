#!/bin/bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
#
# rack-sim-down.sh: release the rack's DHCP leases and remove the rack (netns, veth, StratumSim, state).
set -uo pipefail
for f in /run/rack-sim/*.udhcpc.pid; do [[ -f $f ]] && kill -USR2 "$(cat "$f")" 2>/dev/null; done
sleep 3
for f in /run/rack-sim/*.udhcpc.pid; do [[ -f $f ]] && kill "$(cat "$f")" 2>/dev/null; rm -f "$f"; done
podman rm -f rack-sim >/dev/null 2>&1
podman volume rm -f rack-sim-state rack-sim-traces >/dev/null 2>&1
for p in $(lsns -t net -n -o PID,COMMAND | awk '/_network-anchor/ {print $1}'); do nsenter -t "$p" -n ip link del rs-br 2>/dev/null; done
ip netns del rack-sim 2>/dev/null
rm -rf /run/rack-sim
echo "rack-sim removed"
