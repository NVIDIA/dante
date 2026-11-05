#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
#
# Stage DANTE's DPU shim (nico-hardware-shim, nico-flint and its systemd unit) for the DPU image. The DANTE image
# builds them for linux-arm64 from src/devtech-dpu-shim; deploy-dsx-site stages them under dante/dpu-shim.
set -Eeuo pipefail

[[ $# -eq 1 ]] || { echo "usage: $0 OUTPUT_DIR" >&2; exit 2; }
readonly output=$1
script_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
readonly script_dir
readonly shim_dir=${DSX_SITE_DPU_SHIM_DIR:-$script_dir/../dante/dpu-shim}
readonly arch=${DSX_SITE_HOST_ARCH:?DSX_SITE_HOST_ARCH is required}

[[ $arch == arm64 ]] || { echo "DANTE's DPU shim is built for arm64 only, not $arch" >&2; exit 1; }
for file in nico-hardware-shim nico-flint nico-hardware-shim.service; do
  [[ -f $shim_dir/$file && ! -L $shim_dir/$file ]] || {
    echo "DANTE's prebuilt DPU shim is missing $file: run deploy-dsx-site from the DANTE image (or set DANTE_NICO_VM_TOOLS_DIR)" >&2
    exit 1
  }
done
for file in nico-hardware-shim nico-flint; do
  file -b "$shim_dir/$file" | grep -q 'ELF 64-bit.*ARM aarch64' || { echo "$file is not a linux-arm64 executable" >&2; exit 1; }
done
mkdir -p "$output"
install -m 0755 "$shim_dir/nico-hardware-shim" "$shim_dir/nico-flint" "$output/"
install -m 0644 "$shim_dir/nico-hardware-shim.service" "$output/"
(cd "$output" && sha256sum nico-hardware-shim nico-flint nico-hardware-shim.service >SHA256SUMS)
echo "staged DANTE's DPU shim for $arch"
