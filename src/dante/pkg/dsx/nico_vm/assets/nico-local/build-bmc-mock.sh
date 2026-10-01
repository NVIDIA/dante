#!/bin/sh
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

set -eu

if [ -n "${DANTE_NICO_IMAGE_CACHE_SCRIPT:-}" ]; then
  . "$DANTE_NICO_IMAGE_CACHE_SCRIPT"
fi

if [ "$#" -ne 1 ]; then
  echo "usage: $0 /path/to/infra-controller" >&2
  exit 2
fi

script_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
registry=${NICO_LOCAL_REGISTRY:-localhost:5000/nico}
tag=${NICO_LOCAL_BMC_TAG:-nico-local}
if [ -n "${DANTE_NICO_IMAGE_CACHE_SCRIPT:-}" ]; then
  if dante_vm_cache_pull nico-vm-bmc-mock "linux/amd64" "$registry/bmc-mock:$tag" true; then
    exit 0
  else
    cache_status=$?
    [ "$cache_status" -eq 3 ] || exit "$cache_status"
  fi
fi
work_dir=$(mktemp -d "${TMPDIR:-/tmp}/dante-nico-bmc-build.XXXXXX")
[ -n "$work_dir" ] || {
  echo "could not create bmc-mock build directory" >&2
  exit 1
}
trap 'rm -rf -- "$work_dir"' EXIT HUP INT TERM
if [ -n "${NICO_BMC_SOURCE_REPOSITORY:-}" ] || [ -n "${NICO_BMC_SOURCE_REVISION:-}" ]; then
  : "${NICO_BMC_SOURCE_REPOSITORY:?BMC source repository required}"
  : "${NICO_BMC_SOURCE_REVISION:?BMC source revision required}"
  case "$NICO_BMC_SOURCE_REVISION" in -*) echo 'invalid BMC source revision' >&2; exit 1 ;; esac
  source_dir=$work_dir/bmc-source
  git init -q "$source_dir"
  git -C "$source_dir" remote add origin "$NICO_BMC_SOURCE_REPOSITORY"
  git -C "$source_dir" fetch --depth 1 origin "$NICO_BMC_SOURCE_REVISION"
  git -C "$source_dir" checkout --detach FETCH_HEAD
else
  source_dir=$(CDPATH= cd -- "$1" && pwd)
fi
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

patched_source=$work_dir/infra-controller
install -d -m 0755 "$patched_source"
(
  cd "$source_dir"
  tar --exclude=.git --exclude=target --exclude='target-*' -cf - .
) | tar -xf - -C "$patched_source"
# Build only the simulator implementation whose power observations and reset
# completion semantics have been checked together. In particular, the older
# bmc-event-log.patch logs acceptance before backend execution can fail and
# must never be used as a fallback. Unknown source revisions fail before build.
runtime_patch=$script_dir/bmc-mock/vmctl-bmc-runtime.patch
if patch --dry-run --forward --batch --fuzz=0 --directory "$patched_source" -p1 \
  <"$runtime_patch" >/dev/null 2>&1; then
  patch --forward --batch --fuzz=0 --directory "$patched_source" -p1 <"$runtime_patch"
elif patch --dry-run --reverse --forward --batch --fuzz=0 --directory "$patched_source" -p1 \
  <"$runtime_patch" >/dev/null 2>&1; then
  echo "bmc-mock uses the verified vmctl power/reset implementation"
else
  echo "bmc-mock source is incompatible with the verified vmctl runtime patch; update NICo main or port and validate the simulator patch" >&2
  exit 1
fi
# Firmware overrides and persistent cold-start boot order are already upstream
# in the tested NICo main source. Retain the exact upstream feature checks.
for patch_file in \
  configurable-dpu-firmware.patch \
  persistent-libvirt-boot-order.patch; do
  patch_path=$script_dir/bmc-mock/$patch_file
  if patch --dry-run --forward --batch --fuzz=0 --directory "$patched_source" -p1 \
    <"$patch_path" >/dev/null 2>&1; then
    patch --forward --batch --fuzz=0 --directory "$patched_source" -p1 <"$patch_path"
    continue
  fi
  if patch --dry-run --reverse --forward --batch --fuzz=0 --directory "$patched_source" -p1 \
    <"$patch_path" >/dev/null 2>&1; then
    echo "bmc-mock patch already applied: $patch_file"
    continue
  fi
  bmc_source=$patched_source/crates/bmc-mock/src
  case "$patch_file" in
    configurable-dpu-firmware.patch)
      if grep -Fq 'pub(super) dpu_firmware: DpuFirmwareArgs' "$bmc_source/command_line.rs" &&
        { { grep -Fq 'dpu_firmware: args.dpu_firmware.clone().into()' "$bmc_source/main.rs" &&
            grep -Fq 'firmware_versions: config.dpu_firmware.clone()' "$bmc_source/main.rs"; } ||
          grep -Fq 'firmware_versions: self.dpu_firmware.clone().into()' "$bmc_source/main.rs"; } &&
        grep -Eq '(dpu|self)\.append_configured_firmware_inventory\(&mut config\)' "$bmc_source/machine_info.rs"; then
        echo "bmc-mock uses upstream DPU firmware overrides"
        continue
      fi
      ;;
    persistent-libvirt-boot-order.patch)
      if grep -Fq 'fn reapply_effective_boot_order(' "$bmc_source/libvirt.rs" &&
        grep -Eq 'self\.reapply_effective_boot_order\(\)(\.await)?\?' "$bmc_source/libvirt.rs" &&
        grep -Fq 'fn resolve_persistent_boot_selection(' "$bmc_source/redfish/computer_system.rs"; then
        echo "bmc-mock uses upstream persistent boot order"
        continue
      fi
      ;;
  esac
  echo "bmc-mock patch is incompatible with this NICo source: $patch_file" >&2
  exit 1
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

if [ -n "${DANTE_NICO_IMAGE_CACHE_SCRIPT:-}" ]; then
  dante_vm_cache_publish nico-vm-bmc-mock "$registry/bmc-mock:$tag" true
fi
