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
exec "$real_docker" "$@"
