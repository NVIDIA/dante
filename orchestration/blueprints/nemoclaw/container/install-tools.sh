#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail
architecture=$(dpkg --print-architecture)
case "$architecture" in amd64) aws_arch=x86_64; ssm_arch=ubuntu_64bit; ssm_sha=91cc9a1a8df6f730622d5e11a8610be6e06d5858408e8029b56d0d63aedd0a68;; arm64) aws_arch=aarch64; ssm_arch=ubuntu_arm64; ssm_sha=0f243794403cfae90d5cdb13982e0b60045488cbd29767d47ad2b22e064f83c1;; *) exit 2;; esac
mkdir -p /usr/share/doc/dante /tmp/dante-tools
cd /tmp/dante-tools
curl -fL --retry 5 "https://awscli.amazonaws.com/awscli-exe-linux-${aws_arch}-2.33.2.zip" -o aws.zip
sha256sum aws.zip >> /usr/share/doc/dante/downloads.sha256
unzip -q aws.zip
./aws/install
curl -fL --retry 5 "https://s3.amazonaws.com/session-manager-downloads/plugin/1.2.707.0/${ssm_arch}/session-manager-plugin.deb" -o ssm.deb
printf '%s  %s\n' "$ssm_sha" ssm.deb | sha256sum -c -
sha256sum ssm.deb >> /usr/share/doc/dante/downloads.sha256
dpkg -i ssm.deb
curl -fL --retry 5 "https://releases.hashicorp.com/terraform/1.14.3/terraform_1.14.3_linux_${architecture}.zip" -o terraform.zip
curl -fL --retry 5 "https://releases.hashicorp.com/terraform/1.14.3/terraform_1.14.3_SHA256SUMS" -o terraform.sha256
expected=$(awk -v file="terraform_1.14.3_linux_${architecture}.zip" '$2 == file {print $1}' terraform.sha256)
printf '%s  terraform.zip\n' "$expected" | sha256sum -c -
sha256sum terraform.zip >> /usr/share/doc/dante/downloads.sha256
unzip -q terraform.zip terraform -d /usr/local/bin
dpkg-query -W > /usr/share/doc/dante/runtime-packages.txt
cd /
rm -rf /tmp/dante-tools
