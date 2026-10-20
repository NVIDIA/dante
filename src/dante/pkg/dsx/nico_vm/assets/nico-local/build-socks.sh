#!/bin/sh
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -eu
service_arch=${NICO_SERVICE_ARCH:-arm64}
case "$service_arch" in arm64|amd64) ;; *) echo "unsupported service architecture: $service_arch" >&2; exit 2 ;; esac

if [ -n "${DANTE_NICO_IMAGE_CACHE_SCRIPT:-}" ]; then
  . "$DANTE_NICO_IMAGE_CACHE_SCRIPT"
fi

example_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
socks_image=${NICO_LOCAL_SOCKS_BUILD_IMAGE:-localhost:5000/nico/nico-local-socks:nico-local}
if [ -n "${DANTE_NICO_IMAGE_CACHE_SCRIPT:-}" ]; then
  if dante_vm_cache_pull nico-vm-socks "linux/$service_arch" "$socks_image" true; then
    exit 0
  else
    cache_status=$?
    [ "$cache_status" -eq 3 ] || exit "$cache_status"
  fi
fi
docker buildx build --platform "linux/$service_arch" --push \
  --file "$example_dir/socks/Dockerfile" \
  --tag "$socks_image" "$example_dir/socks"
printf '%s\n' "$socks_image"

if [ -n "${DANTE_NICO_IMAGE_CACHE_SCRIPT:-}" ]; then
  dante_vm_cache_publish nico-vm-socks "$socks_image" true
fi
