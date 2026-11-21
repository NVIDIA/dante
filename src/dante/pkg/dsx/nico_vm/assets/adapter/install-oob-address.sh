#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
# Runs inside the installed BFB OS, before its first boot.
#
# The DPF agent applies netplan and dials the API at once. The apply makes
# networkd configure the management link again, which removes its address
# for a moment, and a dial that lands in that moment fails and costs the
# agent's 30-second retry. The last thing an apply does is start
# netplan-ovs-cleanup.service and wait for it, so have that service wait
# until the management link has its address again.
set -euo pipefail

main() {
    install -d -m 0755 /usr/local/libexec /etc/systemd/system/netplan-ovs-cleanup.service.d
    cat > /usr/local/libexec/dante-oob-address <<'SCRIPT'
#!/bin/bash
# The same service runs early in a boot, before the link is configured at
# all. Only an apply made by the running DPF agent needs the wait.
systemctl --quiet is-active dpu-agent.service || exit 0
# Stay well inside the service's 10-second start timeout.
for attempt in $(seq 1 50); do
  if networkctl status oob_net0 2>/dev/null | grep -q 'State: routable (configured)' &&
     ip -4 -o address show dev oob_net0 scope global | grep -q inet; then
    exit 0
  fi
  sleep 0.1
done
SCRIPT
    chmod 0755 /usr/local/libexec/dante-oob-address
    # A link that never gets its address leaves the agent to retry, as before.
    printf '[Service]\nExecStartPost=-/usr/local/libexec/dante-oob-address\n' \
        > /etc/systemd/system/netplan-ovs-cleanup.service.d/20-dante-oob-address.conf
}

main </dev/null
