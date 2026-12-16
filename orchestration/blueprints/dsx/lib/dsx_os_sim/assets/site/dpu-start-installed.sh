#!/bin/sh
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
# Runs on the stock BMC. The site serves the verified BFB once the board configuration is ready.
set -eu
set -o pipefail
name=bf-bundle-3.4.0-92_26.04_ubuntu-24.04_64k_prod.bfb
sha=691173d8fa6926f79549683ce885347fdf0eee686b3eb54bd176af7b078bf8d1
url="http://$1:18600/bfb/$sha/$name"
until [ -c /dev/rshim0/boot ] && curl -fsSI --max-time 10 "$url" >/dev/null; do sleep 10; done
# A BMC reboot after a partial or completed write must never reinstall over a provisioned DPU.
touch /etc/dpu-bootstrap-started
sync
curl -fsS --max-time 2400 "$url" | dd of=/dev/rshim0/boot bs=65536
