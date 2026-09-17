#!/bin/sh
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

set -eu

[ "$#" -eq 1 ] || {
  echo "usage: $0 /path/to/infra-controller" >&2
  exit 2
}

source_dir=$(CDPATH= cd -- "$1" && pwd)
builder_image=${NICO_ARM64_BUILDER_IMAGE:-build-artifacts-container-cross-aarch64:latest}
target_dir=$source_dir/target-arm64-local
cargo_home=${NICO_LOCAL_CARGO_HOME:-$target_dir/cargo-home}
git_dir=$(git -C "$source_dir" rev-parse --path-format=absolute --git-dir)
git_common_dir=$(git -C "$source_dir" rev-parse --path-format=absolute --git-common-dir)
build_version=$(git -C "$source_dir" describe --tags --always --dirty)
build_sha=$(git -C "$source_dir" rev-parse --short=8 HEAD)

docker build "$source_dir/dev/docker" \
  --file "$source_dir/dev/docker/Dockerfile.build-artifacts-container-cross-aarch64" \
  --tag "$builder_image"

mkdir -p "$target_dir" "$cargo_home"
docker run --rm \
  --volume "$source_dir:/carbide" \
  --volume "$git_common_dir:$git_common_dir:ro" \
  --user "$(id -u):$(id -g)" \
  --env "GIT_DIR=$git_dir" \
  --env GIT_WORK_TREE=/carbide \
  --env GIT_CONFIG_COUNT=1 \
  --env GIT_CONFIG_KEY_0=safe.directory \
  --env GIT_CONFIG_VALUE_0=/carbide \
  --env REPO_ROOT=/carbide \
  --env "VERSION=$build_version" \
  --env "CI_COMMIT_SHORT_SHA=$build_sha" \
  --env CARGO_HOME=/cargo \
  --env CARGO_TARGET_DIR=/carbide/target-arm64-local \
  --volume "$cargo_home:/cargo" \
  "$builder_image" \
  cargo build --locked --release --target=aarch64-unknown-linux-gnu \
    --bin forge-scout --bin forge-dpu-agent --bin forge-dhcp-server

docker run --rm \
  --volume "$source_dir:/carbide" \
  --user "$(id -u):$(id -g)" \
  "$builder_image" \
  aarch64-linux-gnu-strip \
    /carbide/target-arm64-local/aarch64-unknown-linux-gnu/release/forge-scout \
    /carbide/target-arm64-local/aarch64-unknown-linux-gnu/release/forge-dpu-agent \
    /carbide/target-arm64-local/aarch64-unknown-linux-gnu/release/forge-dhcp-server
