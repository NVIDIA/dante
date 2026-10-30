#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
# Compile the source-only payload inside the ARM64 DPU image build.
set -euo pipefail
source_dir=${1:-/tmp/dpu-go-source}
output_dir=${2:-/tmp}
source_dir=$(cd -- "$source_dir" && pwd)
mkdir -p -- "$output_dir"
build() {
  bash "$source_dir/image-build-go.sh" "$source_dir" arm64 "$output_dir/$1" "$2" "${3:-.}"
}
for command in hardware-init firmware-media firmware-installer; do
  name=nico-local-$command
  [[ $command != firmware-media ]] || name=nico-local-dpf-media-seed
  CGO_ENABLED=0 build "$name" "./library/dpu/build/cmd/$command"
done
