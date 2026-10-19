#!/bin/sh
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -eu
service_arch=${NICO_SERVICE_ARCH:-arm64}
case "$service_arch" in arm64|amd64) ;; *) echo "unsupported service architecture: $service_arch" >&2; exit 2 ;; esac

if [ -n "${DANTE_NICO_IMAGE_CACHE_SCRIPT:-}" ]; then
  . "$DANTE_NICO_IMAGE_CACHE_SCRIPT"
fi

[ "$#" -eq 1 ] || { echo "usage: $0 /path/to/infra-controller" >&2; exit 2; }
source_dir=$(CDPATH= cd -- "$1" && pwd)
runtime_dir=$source_dir/target-$service_arch-local/dpu-runtime
image=nico-local/otelcol-contrib:$(git -C "$source_dir" rev-parse --short=12 HEAD)
# Keep NICo's custom processors and real extension telemetry behavior.
otel_cached=false
if [ -n "${DANTE_NICO_IMAGE_CACHE_SCRIPT:-}" ]; then
  if dante_vm_cache_pull nico-vm-otelcol-contrib "linux/$service_arch" "$image" false; then
    otel_cached=true
  else
    cache_status=$?
    [ "$cache_status" -eq 3 ] || exit "$cache_status"
  fi
fi
if [ "$otel_cached" != true ]; then
recipe=$source_dir/bluefield/containers/otelcol-contrib/Dockerfile
if [ "$service_arch" = amd64 ]; then
  mkdir -p "$runtime_dir"
  recipe=$runtime_dir/otelcol.Dockerfile
  python3 - "$source_dir/bluefield/containers/otelcol-contrib/Dockerfile" "$recipe" <<'DANTE_NATIVE_OTEL'
import pathlib, sys
text = pathlib.Path(sys.argv[1]).read_text()
for original, replacement in [("GOARCH=arm64", "GOARCH=amd64"), ("/lib/aarch64-linux-gnu/", "/lib/x86_64-linux-gnu/")]:
    if original not in text:
        raise ValueError("upstream OTel recipe lacks " + original)
    text = text.replace(original, replacement)
pathlib.Path(sys.argv[2]).write_text(text)
DANTE_NATIVE_OTEL
fi
docker build --platform "linux/$service_arch" --tag "$image" \
  --file "$recipe" "$source_dir"
if [ -n "${DANTE_NICO_IMAGE_CACHE_SCRIPT:-}" ]; then
  dante_vm_cache_publish nico-vm-otelcol-contrib "$image" false
fi
fi
container=$(docker create "$image")
trap 'docker rm "$container" >/dev/null' EXIT
mkdir -p "$runtime_dir"
docker cp "$container:/usr/bin/otelcol-contrib" "$runtime_dir/otelcol-contrib"
for file in otel_config.yaml otelcol-wrapper otelcol-wrapper-imports otelcol-wrapper-validate; do
  cp "$source_dir/bluefield/otel/$file" "$runtime_dir/$file"
done
example_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
: "${NICO_HARDWARE_SHIM_BINARY:?DANTE must stage the arm64 hardware shim}"
"$example_dir/build-hbn-shim.sh" "$NICO_HARDWARE_SHIM_BINARY" "$runtime_dir"
