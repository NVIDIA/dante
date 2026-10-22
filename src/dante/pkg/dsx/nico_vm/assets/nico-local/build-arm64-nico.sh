#!/bin/sh
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

set -eu
service_arch=${NICO_SERVICE_ARCH:-arm64}
case "$service_arch" in
  arm64) rust_target=aarch64-unknown-linux-gnu; lib_arch=aarch64-linux-gnu; strip_tool=aarch64-linux-gnu-strip ;;
  amd64) rust_target=x86_64-unknown-linux-gnu; lib_arch=x86_64-linux-gnu; strip_tool=strip ;;
  *) echo "unsupported service architecture: $service_arch" >&2; exit 2 ;;
esac

if [ -n "${DANTE_NICO_IMAGE_CACHE_SCRIPT:-}" ]; then
  . "$DANTE_NICO_IMAGE_CACHE_SCRIPT"
fi

[ "$#" -eq 1 ] || {
  echo "usage: $0 /path/to/infra-controller" >&2
  exit 2
}

source_dir=$(CDPATH= cd -- "$1" && pwd)
builder_image=${NICO_ARM64_BUILDER_IMAGE:-build-artifacts-container-cross-aarch64:latest}
target_dir=$source_dir/target-$service_arch-local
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
compiler_recipe=$source_dir/dev/docker/Dockerfile.build-artifacts-container-cross-aarch64
if [ "$service_arch" = amd64 ]; then
  mkdir -p "$target_dir"
  compiler_recipe=$target_dir/compiler.Dockerfile
  cp "$source_dir/dev/docker/Dockerfile.build-artifacts-container-cross-aarch64" "$compiler_recipe"
  cat >>"$compiler_recipe" <<'DANTE_NATIVE_COMPILER'
RUN apt-get update && apt-get install -y --no-install-recommends \
    g++ libudev-dev:amd64 libssl-dev:amd64 libtss2-dev:amd64 pkg-config && \
    rm -rf /var/lib/apt/lists/*
DANTE_NATIVE_COMPILER
fi
docker build "$source_dir/dev/docker" \
  --file "$compiler_recipe" \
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
  sh -ec 'cp -L "/lib/$1/libudev.so.1" "/lib/$1/libudev.so.1.7.5" /dante-cross-libs/' sh "$lib_arch"
binary_image=nico-local/arm64-binaries:build
if [ "$service_arch" = arm64 ] && [ -n "${DANTE_NICO_IMAGE_CACHE_SCRIPT:-}" ]; then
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
# Preserve the upstream ARM cross environment; native AMD libraries use /.
pkg_config_path=/lib/$lib_arch/pkgconfig
pkg_config_sysroot=/lib/$lib_arch
if [ "$service_arch" = amd64 ]; then
  pkg_config_path=/usr/lib/$lib_arch/pkgconfig
  pkg_config_sysroot=/
fi
set -- --bin forge-dpu-agent --bin forge-dhcp-server
if [ "$service_arch" = arm64 ]; then set -- "$@" --bin forge-scout; fi
set -- "$builder_image" cargo build --locked --release --target="$rust_target" "$@"
if [ -n "${DANTE_CARGO_CACHE_ROOT:-}" ]; then
  case "$DANTE_CARGO_CACHE_ROOT" in
    /*) ;;
    *) echo 'DANTE_CARGO_CACHE_ROOT must be an absolute host path' >&2; exit 1 ;;
  esac
  command -v flock >/dev/null || { echo 'shared Cargo caches require flock' >&2; exit 1; }
  mkdir -p "$DANTE_CARGO_CACHE_ROOT/registry" "$DANTE_CARGO_CACHE_ROOT/git" \
    "$cargo_home/registry" "$cargo_home/git"
  # Share downloads only; credentials and architecture-specific outputs stay local.
  # Each local Cargo home has its own locks, so coordinate on the host as well.
  exec 9>"$DANTE_CARGO_CACHE_ROOT/.runtime.lock"
  flock 9
  set -- --volume "$DANTE_CARGO_CACHE_ROOT/registry:/cargo/registry" \
    --volume "$DANTE_CARGO_CACHE_ROOT/git:/cargo/git" "$@"
fi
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
  --env "CARGO_TARGET_DIR=/carbide/target-$service_arch-local" \
  --env "PKG_CONFIG_PATH=$pkg_config_path" --env "PKG_CONFIG_SYSROOT_DIR=$pkg_config_sysroot" \
  --volume "$cargo_home:/cargo" \
  "$@"

for binary in forge-dpu-agent forge-dhcp-server; do
  docker run --rm --volume "$source_dir:/carbide" --user "$(id -u):$(id -g)" \
    "$builder_image" "$strip_tool" "/carbide/target-$service_arch-local/$rust_target/release/$binary"
done
if [ "$service_arch" = arm64 ]; then
  docker run --rm --volume "$source_dir:/carbide" --user "$(id -u):$(id -g)" \
    "$builder_image" "$strip_tool" "/carbide/target-arm64-local/$rust_target/release/forge-scout"
fi

if [ "$service_arch" = arm64 ] && [ -n "${DANTE_NICO_IMAGE_CACHE_SCRIPT:-}" ]; then
  binary_context=$(mktemp -d)
  for binary in forge-scout forge-dpu-agent forge-dhcp-server; do
    install -m 0755 "$target_dir/aarch64-unknown-linux-gnu/release/$binary" "$binary_context/$binary"
  done
  if [ -n "${DANTE_CARGO_CACHE_ROOT:-}" ]; then flock -u 9; exec 9>&-; fi
  printf 'FROM scratch\nCOPY . /release/\n' | docker build --platform linux/arm64 --tag "$binary_image" --file - "$binary_context"
  rm -rf -- "$binary_context"
  dante_vm_cache_publish nico-vm-arm64-binaries "$binary_image"
elif [ -n "${DANTE_CARGO_CACHE_ROOT:-}" ]; then
  flock -u 9
  exec 9>&-
fi
