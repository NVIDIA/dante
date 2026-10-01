#!/bin/sh
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -eu

if [ -n "${DANTE_NICO_IMAGE_CACHE_SCRIPT:-}" ]; then
  . "$DANTE_NICO_IMAGE_CACHE_SCRIPT"
fi
[ "$#" -eq 2 ] || { echo "usage: $0 /path/to/arm64-shim /path/to/runtime-output" >&2; exit 2; }
shim_binary=$1
runtime_dir=$2
example_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
test -x "$shim_binary"
context=$(mktemp -d)
trap 'rm -rf "$context"' EXIT HUP INT TERM
install -m 0755 "$shim_binary" "$context/nico-hardware-shim"
install -m 0755 "$example_dir/dpu/hbn/entrypoint.sh" "$example_dir/dpu/hbn/healthcheck.sh" "$context/"
image=localhost/nico-sim/doca_hbn:local
hbn_cached=false
if [ -n "${DANTE_NICO_IMAGE_CACHE_SCRIPT:-}" ]; then
  if dante_vm_cache_pull nico-vm-hbn-shim "linux/arm64" "$image" false; then
    hbn_cached=true
  else
    cache_status=$?
    [ "$cache_status" -eq 3 ] || exit "$cache_status"
  fi
fi
if [ "$hbn_cached" != true ]; then
docker build --platform linux/arm64 --tag "$image" \
  --file "$example_dir/dpu/hbn/Dockerfile" "$context"
if [ -n "${DANTE_NICO_IMAGE_CACHE_SCRIPT:-}" ]; then
  dante_vm_cache_publish nico-vm-hbn-shim "$image" false
fi
fi
# A preloaded sandbox image permits cold startup without a registry connection.
pause=registry.k8s.io/pause:3.10
pause_digest=sha256:ee6521f290b2168b6e0935a181d4cff9be1ac3f505666ef0e3c98fae8199917a
docker pull --platform linux/arm64 "$pause@$pause_digest"
docker tag "$pause@$pause_digest" "$pause"
mkdir -p "$runtime_dir"
docker save --output "$runtime_dir/doca_hbn.tar.tmp" "$image" "$pause"
mv "$runtime_dir/doca_hbn.tar.tmp" "$runtime_dir/doca_hbn.tar"
