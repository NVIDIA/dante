#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
# Resolves the official MFT package for an architecture. An explicit
# dpf.mft_*_package_path always wins; otherwise this downloads the pinned
# build from NVIDIA's public CUDA apt repository into the DPF artifact
# cache, so repeat runs reuse the cached .deb instead of refetching it.
mft_package_url() {
  local arch=$1 version=4.34.1.12-1
  case "$arch" in
    arm64) echo "https://developer.download.nvidia.com/compute/cuda/repos/ubuntu2404/sbsa/mft_${version}_arm64.deb" ;;
    amd64) echo "https://developer.download.nvidia.com/compute/cuda/repos/ubuntu2404/x86_64/mft_${version}_amd64.deb" ;;
    *) echo "unsupported MFT architecture: $arch" >&2; return 1 ;;
  esac
}

resolve_mft_package() {
  local arch=$1 configured=${2:-} version=4.34.1.12-1
  if [[ -n $configured ]]; then
    test -s "$configured"
    printf '%s\n' "$configured"
    return 0
  fi
  local cache=$DANTE_DPF_ARTIFACTS/mft
  local cached=$cache/mft_${version}_${arch}.deb
  if [[ ! -s $cached ]]; then
    install -d "$cache"
    local url download
    url=$(mft_package_url "$arch")
    download=$(mktemp "$cached.XXXXXXXX")
    curl --fail --silent --show-error --location --output "$download" "$url"
    mv "$download" "$cached"
  fi
  printf '%s\n' "$cached"
}
