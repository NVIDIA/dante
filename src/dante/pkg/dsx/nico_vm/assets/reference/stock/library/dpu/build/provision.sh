#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail
export DEBIAN_FRONTEND=noninteractive
cloud-init status --wait
apt-get update
apt-get -o DPkg::Lock::Timeout=900 -o Dpkg::Options::=--force-confold install -y --no-install-recommends   curl build-essential ethtool libtss2-esys-3.0.2-0t64 libtss2-tctildr0t64 openssl
bash /tmp/build-go-tools.sh
bash /tmp/install-mlx5-driver.sh
install -d -m 0755 /etc/modules-load.d /usr/local/libexec /opt/forge /var/lib/hbn
printf '%s\n' mlx5_core fwctl >/etc/modules-load.d/vm-dpu.conf
install -m 0644 /tmp/vm-dpu-mst.service /etc/systemd/system/
systemctl enable vm-dpu-mst.service
bash /tmp/build-scout.sh /tmp/nico-revision /opt/forge/forge-scout
install -D -m 0644 /tmp/nico-revision /usr/share/vm/scout-revision
install -m 0755 /tmp/nico-local-dpf-media-seed /usr/local/libexec/nico-local-dpf-media-seed
install -m 0755 /tmp/nico-local-firmware-installer /usr/local/libexec/nico-local-firmware-installer
install -m 0755 /tmp/nico-local-hardware-init /usr/local/libexec/nico-local-hardware-init
bash /tmp/install-native-runtime.sh
rm -rf -- /tmp/dpu-go-source /tmp/vmctl-go-cache
cloud-init clean --logs
rm -f /var/lib/dbus/machine-id
truncate -s 0 /etc/machine-id
