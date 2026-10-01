#!/bin/sh
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

set -eu

if [ -n "${DANTE_NICO_IMAGE_CACHE_SCRIPT:-}" ]; then
  . "$DANTE_NICO_IMAGE_CACHE_SCRIPT"
fi

example_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
dhcp_image=${NICO_LOCAL_DHCP_SERVER_BUILD_IMAGE:-localhost:5000/nico/forge-dhcp-server:nico-local}

[ "$#" -eq 1 ] || {
  echo "usage: $0 /path/to/infra-controller" >&2
  exit 2
}
infra_source=$(CDPATH= cd -- "$1" && pwd)
binary=$infra_source/target-arm64-local/aarch64-unknown-linux-gnu/release/forge-dhcp-server
[ -x "$binary" ] || {
  echo "arm64 DHCP server is missing: $binary" >&2
  exit 1
}

if [ -n "${DANTE_NICO_IMAGE_CACHE_SCRIPT:-}" ]; then
  if dante_vm_cache_pull nico-vm-forge-dhcp-server "linux/arm64" "$dhcp_image" true; then
    exit 0
  else
    cache_status=$?
    [ "$cache_status" -eq 3 ] || exit "$cache_status"
  fi
fi
docker buildx build --platform linux/arm64 --target dhcp-server --push \
  --file "$example_dir/arm64-services.Dockerfile" \
  --tag "$dhcp_image" "$infra_source"

printf '%s\n' "$dhcp_image"

if [ -n "${DANTE_NICO_IMAGE_CACHE_SCRIPT:-}" ]; then
  dante_vm_cache_publish nico-vm-forge-dhcp-server "$dhcp_image" true
fi
