#!/bin/sh
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -eu

example_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
socks_image=${NICO_LOCAL_SOCKS_BUILD_IMAGE:-localhost:5000/nico/nico-local-socks:nico-local}
docker buildx build --platform linux/arm64 --push \
  --file "$example_dir/socks/Dockerfile" \
  --tag "$socks_image" "$example_dir/socks"
printf '%s\n' "$socks_image"
