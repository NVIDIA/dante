#!/bin/sh
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
# Run inside a guestless DPU worker after installing openvswitch-switch.
set -eu
test "$(systemd-detect-virt --container)" = lxc
install -d /etc/systemd/system/ovs-vswitchd.service.d /etc/tmpfiles.d
cat > /etc/systemd/system/ovs-vswitchd.service.d/guestless.conf <<'UNIT'
[Service]
Type=simple
ExecStart=
ExecStart=/usr/sbin/ovs-vswitchd unix:/run/openvswitch/db.sock --pidfile --no-chdir
ExecStop=
UNIT
# The selected DPF chart binds its native OVS path at this alias.
if [ -d /run/nico-local-ovs ] && [ ! -L /run/nico-local-ovs ]; then
  rmdir /run/nico-local-ovs
fi
printf 'L /run/nico-local-ovs - - - - /run/openvswitch\n' > /etc/tmpfiles.d/dsx-worker-ovs.conf
systemd-tmpfiles --create /etc/tmpfiles.d/dsx-worker-ovs.conf
systemctl daemon-reload
if systemctl is-failed --quiet ovs-vswitchd; then systemctl reset-failed ovs-vswitchd; fi
systemctl start ovsdb-server
for b in br-sfc br-hbn; do
 ovs-vsctl --no-wait --may-exist add-br "$b" -- set Bridge "$b" datapath_type=netdev fail_mode=secure
done
# The stock service-chain controller creates the patch pairs on these
# per-PF/VF bridges once it sees the modeled host-side uplinks.
for index in host $(seq 0 13); do
    if [ "$index" = host ]; then
        bridge=br-vpc
        uplink=phost
    else
        bridge=br-vf$index
        uplink=pvf$index
    fi
    ovs-vsctl --no-wait --may-exist add-br "$bridge" -- set Bridge "$bridge" \
        datapath_type=netdev fail_mode=standalone -- br-set-external-id "$bridge" bridge-uplink "$uplink"
done
# The umbrella unit restores both the database and datapath on a worker restart.
systemctl enable --now openvswitch-switch.service
for attempt in $(seq 1 15); do
    if ovs-appctl dpif/show 2>/dev/null | grep -Eq '^(doca|netdev)@ovs-netdev:'; then exit 0; fi
    sleep 1
done
echo 'Software OVS datapath failed to start' >&2
exit 1
