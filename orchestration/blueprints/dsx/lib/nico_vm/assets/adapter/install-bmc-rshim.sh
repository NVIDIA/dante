#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail
export DEBIAN_FRONTEND=noninteractive
apt-get update
apt-get install -y --no-install-recommends autoconf automake build-essential libtool pkg-config libusb-1.0-0-dev libpci-dev libfuse3-dev libssl-dev zlib1g-dev curl patch jq
deb=$(mktemp)
trap 'rm -f "$deb"' EXIT
curl -fsSL --retry 3 -o "$deb" https://linux.mellanox.com/public/repo/doca/3.4.0/ubuntu24.04/arm64-sbsa/pool/rshim_2.7.3-0.g17aaf11.2604086_arm64.deb
echo "b796cf5ec6b665acfb957f83df5a6a6be5b505bf5c3e67aaa10fa913e8f31cbb  $deb" | sha256sum -c -
dpkg-deb -x "$deb" /tmp/dante-rshim-tools
# bfb-install invokes the matching bundle tools. Build the DMA-enabled daemon separately.
for tool in bfb-install bf-reg bf-pldm-ver mlx-mkbfb bfb-tool fwpkg_unpack.py; do
  install -m 0755 "/tmp/dante-rshim-tools/usr/sbin/$tool" /usr/local/sbin/
done
install -D -m 0644 /tmp/dante-rshim-tools/usr/share/doc/rshim/copyright /usr/share/doc/dante-rshim/copyright
bash /tmp/rshim-install/guest/build.sh
install -D -m 0644 /tmp/rshim-install/stock-bfb.json /usr/share/nico-local/rshim/stock-bfb.json
cat >/etc/systemd/system/nico-local-rshim.service <<'UNIT'
[Unit]
Description=DANTE RShim transport
After=systemd-modules-load.service
[Service]
ExecStart=/usr/local/sbin/rshim --force --foreground
Restart=on-failure
[Install]
WantedBy=multi-user.target
UNIT
ln -sf nico-local-rshim.service /etc/systemd/system/dsx-site-rshim.service
