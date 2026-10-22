#!/bin/sh
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -eu

# Only the exact upstream PXE/BFB tasks use the prepared native containers.
# Other Cargo commands retain the original host executable and arguments.
managed_bfb=false
if [ "$#" -eq 6 ] && [ "$1" = make ] && [ "$2" = --cwd ] &&
   [ "$3" = pxe ] && [ "$4" = --env ] && [ "$5" = SA_ENABLEMENT=1 ] &&
   [ "$6" = build-boot-artifacts-bfb-sa ] && [ -n "${DANTE_NICO_BFB_BUILDER:-}" ]; then
  managed_bfb=true
fi
if [ "$#" -ne 6 ] || [ "$1" != make ] || [ "$2" != --cwd ] ||
   [ "$3" != pxe ] || [ "$4" != --env ] || [ "$5" != SA_ENABLEMENT=1 ] ||
   [ "$6" != build-boot-artifacts-x86-host-sa ]; then
  if [ "$managed_bfb" != true ]; then
    if [ -z "${DANTE_NICO_HOST_CARGO:-}" ]; then
      echo "this NICo source requires host Cargo for an additional build task: $*" >&2
      exit 1
    fi
    exec "$DANTE_NICO_HOST_CARGO" "$@"
  fi
fi

source_root=${DANTE_NICO_PXE_SOURCE:?}
builder_image=${DANTE_NICO_PXE_BUILDER:?}
cargo_cache=$source_root/target/dante-pxe/cargo
sccache=$source_root/target/dante-pxe/sccache
mkdir -p "$cargo_cache" "$sccache"
if [ -n "${DANTE_CARGO_CACHE_ROOT:-}" ]; then
  case "$DANTE_CARGO_CACHE_ROOT" in
    /*) ;;
    *) echo 'DANTE_CARGO_CACHE_ROOT must be an absolute host path' >&2; exit 1 ;;
  esac
  command -v flock >/dev/null || { echo 'shared Cargo caches require flock' >&2; exit 1; }
  mkdir -p "$DANTE_CARGO_CACHE_ROOT/registry" "$DANTE_CARGO_CACHE_ROOT/git" \
    "$cargo_cache/registry" "$cargo_cache/git"
  # Separate Cargo homes do not share Cargo's lock files. The outer lock also
  # covers the BFB task's nested compiler without reacquiring it in the wrapper.
  exec 9>"$DANTE_CARGO_CACHE_ROOT/.runtime.lock"
  flock 9
  cleanup_shared_cargo() {
    status=$?
    # PXE/BFB require root. Restore host ownership even when Cargo fails, before
    # a DPF/VM build reuses these downloads as the unprivileged host user.
    # A restored native artifact never ran Cargo and needs no cleanup container.
    if [ -n "$(find "$DANTE_CARGO_CACHE_ROOT/registry" "$DANTE_CARGO_CACHE_ROOT/git" ! -user "$(id -u)" -print -quit)" ]; then
      docker run --rm \
        --volume "$DANTE_CARGO_CACHE_ROOT/registry:/cargo/registry" \
        --volume "$DANTE_CARGO_CACHE_ROOT/git:/cargo/git" \
        "$builder_image" chown -R "$(id -u):$(id -g)" /cargo/registry /cargo/git || {
          [ "$status" -ne 0 ] || status=1
        }
    fi
    exit "$status"
  }
  trap cleanup_shared_cargo EXIT
fi
version=${VERSION:-}
if [ -n "$version" ]; then
  package_version=$(printf '%s' "$version" | sed 's/^v//')
else
  package_version=$(git -C "$source_root" describe --tags --first-parent --always --long | sed 's/^v//')
  case "$package_version" in [0-9]*) ;; *) package_version=0.0.0-$package_version ;; esac
fi

if [ "$managed_bfb" = true ]; then
  # The official BFB task launches its cross compiler through the host daemon.
  # Identical source/cache paths make those nested bind mounts resolve correctly.
  set -- docker run --rm --privileged \
    --volume "$source_root:$source_root" --volume "$cargo_cache:$cargo_cache" \
    --volume "$sccache:$sccache" --volume /var/run/docker.sock:/var/run/docker.sock \
    --workdir "$source_root" --env "CARGO_HOME=$cargo_cache" --env "SCCACHE_DIR=$sccache" \
    --env DOCKER_HOST=unix:///var/run/docker.sock --env DOCKER_CONTEXT=default \
    --env "DANTE_NICO_PXE_SOURCE=$source_root" --env "DANTE_NICO_BFB_PLATFORM=${DANTE_NICO_BFB_PLATFORM:?}" \
    --env SA_ENABLEMENT=1 --env "PKG_VERSION=$package_version" --env "VERSION=$version" \
    --env "HOST_UID=$(id -u)" --env "HOST_GID=$(id -g)"
  if [ -n "${DANTE_NICO_BFB_KERNEL_CONFIG_DIR:-}" ]; then
    for profile in scout-oss-aarch64 scout-loader-aarch64; do
      kernel_config=$DANTE_NICO_BFB_KERNEL_CONFIG_DIR/$profile.mkosi.conf
      [ -f "$kernel_config" ] && [ ! -L "$kernel_config" ] || {
        echo "validated BFB kernel profile is unavailable: $profile" >&2
        exit 1
      }
      set -- "$@" --volume "$kernel_config:$source_root/pxe/mkosi.profiles/$profile/mkosi.conf:ro"
    done
  fi
  docker_config=${DOCKER_CONFIG:-$HOME/.docker}
  if [ -d "$docker_config" ]; then
    # Includes the scoped anonymous helper's bin directory. Credentials remain
    # read-only and the outer source-build helper deletes the temporary copy.
    set -- "$@" --volume "$docker_config:$docker_config:ro" --env "DOCKER_CONFIG=$docker_config"
  fi
  if [ -n "${DANTE_CARGO_CACHE_ROOT:-}" ]; then
    set -- "$@" --env "DANTE_CARGO_CACHE_ROOT=$DANTE_CARGO_CACHE_ROOT" \
      --volume "$DANTE_CARGO_CACHE_ROOT/registry:$cargo_cache/registry" \
      --volume "$DANTE_CARGO_CACHE_ROOT/git:$cargo_cache/git"
    builder_image=$DANTE_NICO_BFB_BUILDER
  fi
  "$@" "$DANTE_NICO_BFB_BUILDER" sh -c '
    export PATH="$DANTE_NICO_PXE_SOURCE/target/dante-pxe/bfb-wrapper:${DOCKER_CONFIG:-/root/.docker}/bin:$PATH"
    git config --global --add safe.directory "$DANTE_NICO_PXE_SOURCE"
    git config --global --add safe.directory "$DANTE_NICO_PXE_SOURCE/pxe/ipxe/upstream"
    r=0
    cargo make --cwd pxe --env "PKG_VERSION=$PKG_VERSION" --env SA_ENABLEMENT=1 build-boot-artifacts-bfb-sa || r=$?
    chown -R "$HOST_UID:$HOST_GID" "$DANTE_NICO_PXE_SOURCE" 2>/dev/null || true
    exit "$r"
  '
  exit 0
fi

# This is the pinned source's pxe-docker-x86 execution contract. Binfmt setup is
# a host prerequisite; do not replace its registered interpreter during a build.
set --
if [ -n "${DANTE_CARGO_CACHE_ROOT:-}" ]; then
  set -- --volume "$DANTE_CARGO_CACHE_ROOT/registry:/cargo/registry" \
    --volume "$DANTE_CARGO_CACHE_ROOT/git:/cargo/git"
fi
docker run --rm --privileged \
  --volume "$source_root:/code" --volume "$cargo_cache:/cargo" --volume "$sccache:/sccache" \
  --workdir /code --env CARGO_HOME=/cargo --env SCCACHE_DIR=/sccache \
  --env SA_ENABLEMENT=1 --env "PKG_VERSION=$package_version" --env "VERSION=$version" \
  --env "HOST_UID=$(id -u)" --env "HOST_GID=$(id -g)" "$@" "$builder_image" \
  sh -c 'git config --global --add safe.directory /code && git config --global --add safe.directory /code/pxe/ipxe/upstream && r=0; cargo make --cwd pxe --env PKG_VERSION=${PKG_VERSION} --env SA_ENABLEMENT=1 build-boot-artifacts-x86-host-sa || r=$?; chown -R ${HOST_UID}:${HOST_GID} /code 2>/dev/null || true; exit $r'
