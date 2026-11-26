#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail
architecture=$(dpkg --print-architecture)
case "$architecture" in amd64) aws_arch=x86_64; ssm_arch=ubuntu_64bit; ssm_sha=91cc9a1a8df6f730622d5e11a8610be6e06d5858408e8029b56d0d63aedd0a68;; arm64) aws_arch=aarch64; ssm_arch=ubuntu_arm64; ssm_sha=0f243794403cfae90d5cdb13982e0b60045488cbd29767d47ad2b22e064f83c1;; *) exit 2;; esac
mkdir -p /usr/share/doc/dante /tmp/dante-tools
cd /tmp/dante-tools
curl -fL --retry 5 "https://get.helm.sh/helm-v3.21.4-linux-${architecture}.tar.gz" -o helm.tar.gz
curl -fL --retry 5 "https://get.helm.sh/helm-v3.21.4-linux-${architecture}.tar.gz.sha256sum" -o helm.sha256
# Upstream checksum names the release tarball.
printf '%s  helm.tar.gz\n' "$(awk '{print $1}' helm.sha256)" | sha256sum -c -
sha256sum helm.tar.gz >> /usr/share/doc/dante/downloads.sha256
tar -xzf helm.tar.gz
install -m 0755 "linux-${architecture}/helm" /usr/local/bin/helm
curl -fL --retry 5 "https://dl.k8s.io/release/v1.32.13/bin/linux/${architecture}/kubectl" -o kubectl
curl -fL --retry 5 "https://dl.k8s.io/release/v1.32.13/bin/linux/${architecture}/kubectl.sha256" -o kubectl.sha256
printf '%s  kubectl\n' "$(cat kubectl.sha256)" | sha256sum -c -
sha256sum kubectl >> /usr/share/doc/dante/downloads.sha256
install -m 0755 kubectl /usr/local/bin/kubectl
dpkg-query -W > /usr/share/doc/dante/runtime-packages.txt
cd /
rm -rf /tmp/dante-tools
