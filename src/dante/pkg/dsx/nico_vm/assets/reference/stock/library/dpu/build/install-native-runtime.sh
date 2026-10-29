#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
# Install shared native runtime; site configuration belongs to the consumer.
set -euo pipefail
test -x /usr/bin/flint && /usr/bin/flint -v
systemctl mask systemd-networkd-wait-online.service
install -d -m 0755 /etc/modules-load.d /etc/tmpfiles.d /usr/local/libexec /usr/local/sbin /opt/mellanox/iproute2/sbin /etc/vm /opt/forge /data /var/lib/hbn /etc/systemd/network/10-netplan-runtime.network.d
install -m 0644 /tmp/00-vm-nico-host.network /etc/systemd/network/00-vm-nico-host.network
install -m 0644 /tmp/00-vm-nico-pf.network /etc/systemd/network/00-vm-nico-pf.network
install -m 0644 /tmp/vm-interface-discovery /usr/local/libexec/vm-interface-discovery
install -m 0644 /tmp/vm-machine-interface-id /usr/local/libexec/vm-machine-interface-id
install -m 0755 /tmp/vm-dpu-first-boot /usr/local/libexec/vm-dpu-first-boot
install -m 0755 /tmp/run-nico-dpu-scout /usr/local/libexec/run-nico-dpu-scout
install -d -m 0755 /etc/needrestart/conf.d
install -m 0644 /tmp/90-nico-local-needrestart.conf /etc/needrestart/conf.d/90-nico-local-needrestart.conf
chmod 0755 /tmp/install-nico-local-kubernetes
NICO_LOCAL_KUBERNETES_MINOR=v1.34 /tmp/install-nico-local-kubernetes
chmod 0755 /tmp/install-nico-local-doca-openvswitch
/tmp/install-nico-local-doca-openvswitch
install -d -m 0755 /etc/systemd/system/netplan-ovs-cleanup.service.d
install -m 0644 /tmp/10-nico-local-netplan-timeout.conf /etc/systemd/system/netplan-ovs-cleanup.service.d/10-nico-local-netplan-timeout.conf
test -x /opt/cni/bin/loopback
install -d -m 0755 /etc/cni/net.d
install -m 0644 /tmp/99-loopback.conf /etc/cni/net.d/99-loopback.conf
install -m 0644 /tmp/nico-local-dpf.modules.conf /etc/modules-load.d/nico-local-dpf.conf
install -m 0644 /tmp/nico-local-dpf.tmpfiles.conf /etc/tmpfiles.d/nico-local-dpf.conf
install -m 0644 /tmp/nico-local-dpf-media-seed.service /etc/systemd/system/nico-local-dpf-media-seed.service
install -m 0644 /tmp/nico-local-firmware-status.service /etc/systemd/system/nico-local-firmware-status.service
systemctl enable nico-local-firmware-status.service
install -d -m 0755 /etc/systemd/system/ovs-vswitchd.service.d
install -m 0644 /tmp/20-nico-doca.conf /tmp/30-initial-config.conf /etc/systemd/system/ovs-vswitchd.service.d/
install -m 0644 /tmp/nico-local-ovs-sockets.service /etc/systemd/system/nico-local-ovs-sockets.service
systemctl enable nico-local-ovs-sockets.service
sh /tmp/configure-hbn-apparmor
install -m 0644 /tmp/nico-local-hardware-init.service /etc/systemd/system/nico-local-hardware-init.service
install -m 0755 /tmp/nico-local-native-network /usr/local/libexec/nico-local-native-network
install -m 0755 /tmp/nico-local-native-ovs /usr/local/libexec/nico-local-native-ovs
install -m 0644 /tmp/nico-local-native-network.service /etc/systemd/system/nico-local-native-network.service
install -m 0755 /tmp/nico-local-disable-gro /usr/local/libexec/nico-local-disable-gro
install -m 0644 /tmp/nico-local-disable-gro.service /etc/systemd/system/nico-local-disable-gro.service
install -m 0644 /tmp/nico-local-disable-gro.timer /etc/systemd/system/nico-local-disable-gro.timer
systemctl enable nico-local-disable-gro.timer
systemctl enable nico-local-native-network.service
systemctl enable nico-local-hardware-init.service
systemctl enable nico-local-dpf-media-seed.service
install -m 0755 /tmp/configure-nico-local-kubelet-node-ip /usr/local/libexec/nico-local-configure-kubelet-node-ip
install -m 0644 /tmp/10-nico-local-runtime-dns.conf /etc/systemd/network/10-netplan-runtime.network.d/10-nico-local-dns.conf
install -d -m 0700 /opt/forge
install -d -m 0755 /etc/containers/registries.conf.d
ln -sfn /run/systemd/resolve/resolv.conf /etc/resolv.conf
install -d -m 0755 /usr/share/vm
printf '%s\n' native-v1 >/usr/share/vm/dpu-runtime
