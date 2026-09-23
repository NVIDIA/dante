#!/bin/sh
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -eu

[ "$#" -eq 1 ] || { echo "usage: $0 /path/to/infra-controller" >&2; exit 2; }
source_dir=$(CDPATH= cd -- "$1" && pwd)
runtime_dir=$source_dir/target-arm64-local/dpu-runtime
image=nico-local/otelcol-contrib:$(git -C "$source_dir" rev-parse --short=12 HEAD)
# Keep NICo's custom processors and real extension telemetry behavior.
docker build --platform linux/arm64 --tag "$image" \
  --file "$source_dir/bluefield/containers/otelcol-contrib/Dockerfile" "$source_dir"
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
