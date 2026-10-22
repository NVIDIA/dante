#!/bin/sh
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -eu
real_docker=${DANTE_NICO_BFB_DOCKER:-/usr/bin/docker}

# This exact upstream task is satisfied by the source-pinned compiler prepared
# before the BFB task. Every other Docker invocation retains its arguments.
if [ "$#" -eq 6 ] && [ "$1" = build ] &&
   [ "$2" = "${DANTE_NICO_PXE_SOURCE:?}/dev/docker" ] && [ "$3" = -f ] &&
   [ "$4" = "$DANTE_NICO_PXE_SOURCE/dev/docker/Dockerfile.build-artifacts-container-cross-aarch64" ] &&
   [ "$5" = -t ] && [ "$6" = build-artifacts-container-cross-aarch64 ]; then
  actual=$("$real_docker" image inspect --format '{{.Os}}/{{.Architecture}}' build-artifacts-container-cross-aarch64:latest)
  [ "$actual" = "${DANTE_NICO_BFB_PLATFORM:?}" ] || {
    echo "BFB compiler platform mismatch: $actual" >&2
    exit 1
  }
  printf 'Using prepared native BFB cross compiler\n'
  exit 0
fi

# The host daemon cannot see registry/git bind mounts made only in the outer
# BFB container. Forward those mounts for the pinned nested Cargo compiler.
# Other containers (including stripping/packaging commands) retain their args.
if [ "${1:-}" = run ] && [ -n "${DANTE_CARGO_CACHE_ROOT:-}" ] && [ -n "${CARGO_HOME:-}" ]; then
  compiler=false
  cargo_environment=false
  cargo_volume=false
  for arg in "$@"; do
    case "$arg" in
      build-artifacts-container-cross-aarch64:latest) compiler=true ;;
      CARGO_HOME=/cargo) cargo_environment=true ;;
      "$CARGO_HOME:/cargo") cargo_volume=true ;;
    esac
  done
  if [ "$compiler" = true ] && [ "$cargo_environment" = true ] && [ "$cargo_volume" = true ]; then
    shift
    exec "$real_docker" run \
      --volume "$DANTE_CARGO_CACHE_ROOT/registry:/cargo/registry" \
      --volume "$DANTE_CARGO_CACHE_ROOT/git:/cargo/git" "$@"
  fi
fi
exec "$real_docker" "$@"
