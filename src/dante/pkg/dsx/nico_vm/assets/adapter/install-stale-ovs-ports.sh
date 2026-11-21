#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
# Runs inside the installed BFB OS, before its first boot.
#
# A DPU restart leaves the previous boot's pod ports in the OVS database.
# The DPF CNI removes them one at a time when the pods start again, and each
# removal fails or waits on an OVS that is still probing its devices, so the
# HBN pod fails to start for minutes. Those pods are gone after a restart.
# Start br-hbn empty, as NICo's own OVS script does on a real DPU, and drop
# every other port the CNI added.
set -euo pipefail

main() {
    install -d -m 0755 /usr/local/libexec /etc/systemd/system/ovsdb-server.service.d
    cat > /usr/local/libexec/dante-stale-ovs-ports <<'SCRIPT'
#!/bin/bash
set -euo pipefail
# A running OVS carries live pod ports; only a boot starts without them.
if systemctl is-active --quiet ovs-vswitchd.service; then exit 0; fi
# Once per boot: a later restart of the database keeps the ports of live pods.
[ ! -e /run/dante-stale-ovs-ports ] || exit 0
vsctl() { ovs-vsctl --timeout=15 --no-wait "$@"; }
vsctl --if-exists del-br br-hbn
for port in $(vsctl --bare --columns=name find Port external_ids:owner=ovs-cni.network.kubevirt.io); do
  vsctl --if-exists del-port "$port"
done
# Recorded only once the ports are gone, so a failed cleanup is tried again.
touch /run/dante-stale-ovs-ports
SCRIPT
    chmod 0755 /usr/local/libexec/dante-stale-ovs-ports
    # Run once the database is up, before anything adds the bridges back.
    # A failure leaves the ports for the CNI to remove, as before.
    printf '[Service]\nExecStartPost=-/usr/local/libexec/dante-stale-ovs-ports\n' \
        > /etc/systemd/system/ovsdb-server.service.d/20-dante-stale-ports.conf
}

main </dev/null
