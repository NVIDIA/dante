#!/bin/sh
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

set -eu

if [ -n "${DANTE_NICO_IMAGE_CACHE_SCRIPT:-}" ]; then
  . "$DANTE_NICO_IMAGE_CACHE_SCRIPT"
fi

case "$(uname -m)" in
  aarch64|arm64) builder_arch=arm64 ;;
  x86_64|amd64) builder_arch=amd64 ;;
  *) echo 'NICo PXE builder requires Linux amd64 or arm64' >&2; exit 1 ;;
esac
builder_base_image=${NICO_LOCAL_PXE_BUILDER_BASE_IMAGE:-docker.io/library/debian:trixie-slim}
builder_image=${NICO_LOCAL_PXE_BUILDER_IMAGE:-nico-local-pxe-builder:nico-local-$builder_arch-trixie-v1}

if [ -n "${DANTE_NICO_IMAGE_CACHE_SCRIPT:-}" ]; then
  if dante_vm_cache_pull nico-vm-pxe-builder "linux/$builder_arch" "$builder_image" false; then
    exit 0
  else
    cache_status=$?
    [ "$cache_status" -eq 3 ] || exit "$cache_status"
  fi
fi

prep_container=
cleanup() {
  if [ -n "$prep_container" ]; then
    docker rm -f "$prep_container" >/dev/null 2>&1 || true
  fi
}
trap cleanup EXIT HUP INT TERM

if ! docker image inspect "$builder_image" >/dev/null 2>&1; then
  prep_container="nico-local-pxe-builder-$(id -u)-$$"
  docker create --platform "linux/$builder_arch" --name "$prep_container" --entrypoint sh "$builder_base_image" -ec '
    apt-get update
    DEBIAN_FRONTEND=noninteractive NEEDRESTART_SUSPEND=1 apt-get install -y --no-install-recommends \
      binutils bubblewrap btrfs-progs cpio debian-archive-keyring debootstrap \
      dosfstools e2fsprogs erofs-utils fakeroot file mtools openssl \
      python3-pefile kmod qemu-utils sbsigntool squashfs-tools systemd systemd-boot \
      systemd-boot-efi systemd-repart systemd-ukify uidmap util-linux \
      xfsprogs xz-utils zstd
    rm -rf /var/lib/apt/lists/*
  ' >/dev/null
  docker start --attach "$prep_container"
  docker commit "$prep_container" "$builder_image" >/dev/null
  docker rm "$prep_container" >/dev/null
  prep_container=
fi

actual_platform=$(docker image inspect --format '{{.Os}}/{{.Architecture}}' "$builder_image")
[ "$actual_platform" = "linux/$builder_arch" ] || {
  echo "PXE builder has platform $actual_platform; expected linux/$builder_arch" >&2
  exit 1
}
if [ -n "${DANTE_NICO_IMAGE_CACHE_SCRIPT:-}" ]; then
  dante_vm_cache_publish nico-vm-pxe-builder "$builder_image" false
fi
