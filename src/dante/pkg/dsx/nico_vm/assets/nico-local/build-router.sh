#!/bin/sh
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

# Builds and pushes the nico-local-router image (FRR + iproute2 + iptables)
# that k8s/router.yaml runs as the lab's EVPN gateway and that the DPU
# hardware shim runs as each tenant VRF's nico-evpn FRR container. Until this
# script existed the image had to be pushed by hand, so a fresh station had
# nothing at :nico-local and every routed tenant VPC failed to come up.
set -eu

if [ -n "${DANTE_NICO_IMAGE_CACHE_SCRIPT:-}" ]; then
  . "$DANTE_NICO_IMAGE_CACHE_SCRIPT"
fi

example_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
router_image=${NICO_LOCAL_ROUTER_BUILD_IMAGE:-localhost:5000/nico/nico-local-router:nico-local}

if [ -n "${DANTE_NICO_IMAGE_CACHE_SCRIPT:-}" ]; then
  if dante_vm_cache_pull nico-vm-router "linux/arm64" "$router_image" true; then
    exit 0
  else
    cache_status=$?
    [ "$cache_status" -eq 3 ] || exit "$cache_status"
  fi
fi
docker buildx build --platform linux/arm64 --push \
  --file "$example_dir/router/Dockerfile" \
  --tag "$router_image" "$example_dir/router"

printf '%s\n' "$router_image"

if [ -n "${DANTE_NICO_IMAGE_CACHE_SCRIPT:-}" ]; then
  dante_vm_cache_publish nico-vm-router "$router_image" true
fi
