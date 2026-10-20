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
dhcp_image=${NICO_LOCAL_DHCP_SERVER_BUILD_IMAGE:-localhost:5000/nico/forge-dhcp-server:nico-local}

[ "$#" -eq 1 ] || {
  echo "usage: $0 /path/to/infra-controller" >&2
  exit 2
}
infra_source=$(CDPATH= cd -- "$1" && pwd)
rust_target=aarch64-unknown-linux-gnu
if [ "$service_arch" = amd64 ]; then rust_target=x86_64-unknown-linux-gnu; fi
binary=$infra_source/target-$service_arch-local/$rust_target/release/forge-dhcp-server
[ -x "$binary" ] || {
  echo "arm64 DHCP server is missing: $binary" >&2
  exit 1
}

if [ -n "${DANTE_NICO_IMAGE_CACHE_SCRIPT:-}" ]; then
  if dante_vm_cache_pull nico-vm-forge-dhcp-server "linux/$service_arch" "$dhcp_image" true; then
    exit 0
  else
    cache_status=$?
    [ "$cache_status" -eq 3 ] || exit "$cache_status"
  fi
fi
docker buildx build --build-arg "NICO_TARGET_DIR=target-$service_arch-local" --build-arg "NICO_RUST_TARGET=$rust_target" \
  --build-arg "NICO_LIBDIR=${rust_target%-unknown-linux-gnu}-linux-gnu" --platform "linux/$service_arch" --target dhcp-server --push \
  --file "$example_dir/arm64-services.Dockerfile" \
  --tag "$dhcp_image" "$infra_source"

printf '%s\n' "$dhcp_image"

if [ -n "${DANTE_NICO_IMAGE_CACHE_SCRIPT:-}" ]; then
  dante_vm_cache_publish nico-vm-forge-dhcp-server "$dhcp_image" true
fi
