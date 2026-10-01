#!/bin/sh
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

set -eu

if [ -n "${DANTE_NICO_IMAGE_CACHE_SCRIPT:-}" ]; then
  . "$DANTE_NICO_IMAGE_CACHE_SCRIPT"
fi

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

case "$(uname -m)" in aarch64|arm64) builder_arch=arm64 ;; x86_64|amd64) builder_arch=amd64 ;; *) exit 1 ;; esac
builder_cached=false
if [ -n "${DANTE_NICO_IMAGE_CACHE_SCRIPT:-}" ]; then
  if dante_vm_cache_pull nico-vm-arm64-builder "linux/$builder_arch" "$builder_image" false; then
    builder_cached=true
  else
    cache_status=$?
    [ "$cache_status" -eq 3 ] || exit "$cache_status"
  fi
fi
if [ "$builder_cached" != true ]; then
docker build "$source_dir/dev/docker" \
  --file "$source_dir/dev/docker/Dockerfile.build-artifacts-container-cross-aarch64" \
  --tag "$builder_image"

if [ -n "${DANTE_NICO_IMAGE_CACHE_SCRIPT:-}" ]; then
  dante_vm_cache_publish nico-vm-arm64-builder "$builder_image" false
fi
fi
# Buildx's container driver cannot read daemon-local FROM images. Export the
# exact target libraries into the build context used by both runtime images.
mkdir -p "$target_dir/cross-libs"
docker run --rm --user "$(id -u):$(id -g)" \
  --volume "$target_dir/cross-libs:/dante-cross-libs" "$builder_image" \
  sh -ec 'cp -L /lib/aarch64-linux-gnu/libudev.so.1 /lib/aarch64-linux-gnu/libudev.so.1.7.5 /dante-cross-libs/'
binary_image=nico-local/arm64-binaries:build
if [ -n "${DANTE_NICO_IMAGE_CACHE_SCRIPT:-}" ]; then
  if dante_vm_cache_pull nico-vm-arm64-binaries "linux/arm64" "$binary_image" false; then
    binary_container=$(docker create "$binary_image" /bin/true)
    mkdir -p "$target_dir/aarch64-unknown-linux-gnu/release"
    docker cp "$binary_container:/release/." "$target_dir/aarch64-unknown-linux-gnu/release/"
    docker rm "$binary_container" >/dev/null
    exit 0
  else
    cache_status=$?
    [ "$cache_status" -eq 3 ] || exit "$cache_status"
  fi
fi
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

if [ -n "${DANTE_NICO_IMAGE_CACHE_SCRIPT:-}" ]; then
  binary_context=$(mktemp -d)
  for binary in forge-scout forge-dpu-agent forge-dhcp-server; do
    install -m 0755 "$target_dir/aarch64-unknown-linux-gnu/release/$binary" "$binary_context/$binary"
  done
  printf 'FROM scratch\nCOPY . /release/\n' | docker build --platform linux/arm64 --tag "$binary_image" --file - "$binary_context"
  rm -rf -- "$binary_context"
  dante_vm_cache_publish nico-vm-arm64-binaries "$binary_image"
fi
