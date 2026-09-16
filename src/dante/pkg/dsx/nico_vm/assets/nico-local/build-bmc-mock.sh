#!/bin/sh
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

set -eu

if [ "$#" -ne 1 ]; then
  echo "usage: $0 /path/to/infra-controller" >&2
  exit 2
fi

script_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
source_dir=$(CDPATH= cd -- "$1" && pwd)
[ -f "$source_dir/crates/bmc-mock/Dockerfile" ] || {
  echo "infra-controller checkout is missing crates/bmc-mock/Dockerfile" >&2
  exit 1
}
for command_name in docker patch tar; do
  command -v "$command_name" >/dev/null 2>&1 || {
    echo "required bmc-mock build command is unavailable: $command_name" >&2
    exit 1
  }
done

work_dir=$(mktemp -d "${TMPDIR:-/tmp}/dante-nico-bmc-build.XXXXXX")
[ -n "$work_dir" ] || {
  echo "could not create bmc-mock build directory" >&2
  exit 1
}
trap 'rm -rf -- "$work_dir"' EXIT HUP INT TERM
patched_source=$work_dir/infra-controller
install -d -m 0755 "$patched_source"
(
  cd "$source_dir"
  tar --exclude=.git --exclude=target --exclude='target-*' -cf - .
) | tar -xf - -C "$patched_source"
# The same two downstream patches as upstream vmctl's
# library/bmc/bmc-mock/build.sh. The boot-order patch projects the persistent
# Redfish BootOrder onto the libvirt backend and re-applies it before every
# boot-capable power action: vmctl's network-boot request is one-shot, while
# NICo's cleanup and discovery restarts issue no boot override and rely on a
# network-first persistent order, so without the re-apply a lab host boots its
# disk on every restart after the first.
for patch_file in \
  configurable-dpu-firmware.patch \
  persistent-libvirt-boot-order.patch; do
  patch --batch --fuzz=0 --directory "$patched_source" -p1 \
    <"$script_dir/bmc-mock/$patch_file"
done
dockerfile=$patched_source/crates/bmc-mock/Dockerfile

registry=${NICO_LOCAL_REGISTRY:-localhost:5000/nico}
tag=${NICO_LOCAL_BMC_TAG:-nico-local}
docker buildx build --platform linux/amd64 --push \
  --build-arg VERSION=nico-local \
  --build-arg CI_COMMIT_SHORT_SHA=nico-local \
  --file "$dockerfile" \
  --tag "$registry/bmc-mock:$tag" \
  "$patched_source"
printf '%s\n' "$registry/bmc-mock:$tag"
