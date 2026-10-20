#!/bin/sh
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -eu
service_arch=${NICO_SERVICE_ARCH:-arm64}
case "$service_arch" in arm64|amd64) ;; *) echo "unsupported service architecture: $service_arch" >&2; exit 2 ;; esac

if [ -n "${DANTE_NICO_IMAGE_CACHE_SCRIPT:-}" ]; then
  . "$DANTE_NICO_IMAGE_CACHE_SCRIPT"
fi
[ "$#" -eq 2 ] || { echo "usage: $0 /path/to/arm64-shim /path/to/runtime-output" >&2; exit 2; }
shim_binary=$1
runtime_dir=$2
example_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
test -x "$shim_binary"
if [ "${NICO_SUPPORT_IMAGES_ONLY:-false}" = true ]; then
  python3 - "$shim_binary" "$service_arch" <<'DANTE_SHIM_PLATFORM'
from pathlib import Path
import struct
import sys
with Path(sys.argv[1]).open("rb") as stream:
    header = stream.read(20)
expected = 62 if sys.argv[2] == "amd64" else 183
if len(header) != 20 or header[:6] != b"\x7fELF\x02\x01" or struct.unpack_from("<H", header, 18)[0] != expected:
    raise SystemExit("hardware shim does not match native service architecture " + sys.argv[2])
DANTE_SHIM_PLATFORM
fi
context=$(mktemp -d)
trap 'rm -rf "$context"' EXIT HUP INT TERM
install -m 0755 "$shim_binary" "$context/nico-hardware-shim"
install -m 0755 "$example_dir/dpu/hbn/entrypoint.sh" "$example_dir/dpu/hbn/healthcheck.sh" "$context/"
image=localhost/nico-sim/doca_hbn:local
hbn_cached=false
if [ -n "${DANTE_NICO_IMAGE_CACHE_SCRIPT:-}" ]; then
  if dante_vm_cache_pull nico-vm-hbn-shim "linux/$service_arch" "$image" false; then
    hbn_cached=true
  else
    cache_status=$?
    [ "$cache_status" -eq 3 ] || exit "$cache_status"
  fi
fi
if [ "$hbn_cached" != true ]; then
docker build --platform "linux/$service_arch" --tag "$image" \
  --file "$example_dir/dpu/hbn/Dockerfile" "$context"
if [ -n "${DANTE_NICO_IMAGE_CACHE_SCRIPT:-}" ]; then
  dante_vm_cache_publish nico-vm-hbn-shim "$image" false
fi
fi
# Container-only publication does not create guest preload archives.
[ "${NICO_SUPPORT_IMAGES_ONLY:-false}" != true ] || exit 0
# A preloaded sandbox image permits cold startup without a registry connection.
pause=registry.k8s.io/pause:3.10
pause_digest=sha256:ee6521f290b2168b6e0935a181d4cff9be1ac3f505666ef0e3c98fae8199917a
docker pull --platform "linux/$service_arch" "$pause@$pause_digest"
docker tag "$pause@$pause_digest" "$pause"
mkdir -p "$runtime_dir"
docker save --output "$runtime_dir/doca_hbn.tar.tmp" "$image" "$pause"
mv "$runtime_dir/doca_hbn.tar.tmp" "$runtime_dir/doca_hbn.tar"
