#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail
source "$DANTE_DPF_SOURCE/dante/image-cache.sh"
source "$DANTE_DPF_SOURCE/dante/helper-cache.sh"
runtime=$DANTE_DPF_RUNTIME
source_root=$DANTE_DPF_SOURCE
example=$source_root/examples/nico-local-dpf
lab=$source_root/library/nico/lab
source "$example/host-platform.sh"
nico_local_select_host_platform
source "$(dirname "${BASH_SOURCE[0]}")/resolve-mft.sh"
NICO_LOCAL_MFT_ARM64_DEB=$(resolve_mft_package arm64 "${NICO_LOCAL_MFT_ARM64_DEB:-}")
if [[ $NICO_LOCAL_IMAGE_ARCH == arm64 ]]; then
  NICO_LOCAL_MFT_HOST_DEB=$NICO_LOCAL_MFT_ARM64_DEB
else
  NICO_LOCAL_MFT_HOST_DEB=$(resolve_mft_package amd64 "${NICO_LOCAL_MFT_HOST_DEB:-}")
fi
cd "$source_root"
export GOFLAGS=-buildvcs=false
install -d "$example/host/output"
test -r "$NICO_LOCAL_HOST_FIRMWARE"
ln -sfn "$NICO_LOCAL_HOST_FIRMWARE" "$example/host/output/host-firmware.fd"
build_binary() {
  local architecture=$1 name=$2
  dante_vm_build_helper "$architecture" "$runtime/inputs/$name" "$example/src/$name"
  export "PKR_VAR_nico_local_${name//-/_}_binary=$runtime/inputs/$name"
}
native_image() {
  PKR_VAR_vm_accelerator=kvm PKR_VAR_vm_cpu_model=host "$VM_BIN" --state-dir "$VM_STATE_DIR" image build "$@"
}
arm_image() {
  if [[ $NICO_LOCAL_IMAGE_ARCH == arm64 ]]; then native_image "$@"
  else "$VM_BIN" --state-dir "$VM_STATE_DIR" image build "$@"; fi
}
"$source_root/scripts/require-library-kvm.sh"
bash "$source_root/dante/build-bmc.sh"
for chart in hbn-chart dpu-hardware-chart; do
  CHART_DIRECTORY="$example/src/$chart" bash "$example/src/hbn-chart/tools/publish.sh" \
    "oci://$DANTE_DPF_REGISTRY/$DANTE_DPF_REPOSITORY" --plain-http
done
native_image -t "library/ubuntu-26.04-$NICO_LOCAL_IMAGE_ARCH:latest" "$source_root/library/roots/ubuntu-26.04-$NICO_LOCAL_IMAGE_ARCH/build"
native_image -t "library/tor-$NICO_LOCAL_IMAGE_ARCH:latest" "$source_root/library/network/tor/$NICO_LOCAL_IMAGE_ARCH/build"
PKR_VAR_nico_fabric_arch="$NICO_LOCAL_HOST_ARCH" native_image -t nico-local-dpf/fabric:latest "$example/fabric"
build_binary "$NICO_LOCAL_IMAGE_ARCH" tenant-bgp
build_binary "$NICO_LOCAL_IMAGE_ARCH" vf-link
export PKR_VAR_nico_local_mft_package=$NICO_LOCAL_MFT_HOST_DEB
PKR_VAR_nico_host_arch="$NICO_LOCAL_HOST_ARCH" native_image -t nico-local-dpf/host-os "$example/host-os"
export PKR_VAR_nico_scout_binary=$DANTE_DPF_SCOUT
# DPUs are ARM64 even when the managed hosts use x86 images. Rebuild shared
# helpers after host-os has consumed the native binaries.
for binary in flint firmware-media hardware-init host-link vf-link ovsdb-proxy platform-detect firmware-installer host-firmware-installer; do
  build_binary arm64 "$binary"
done
dante_vm_build_helper "$NICO_LOCAL_IMAGE_ARCH" "$source_root/library/bmc/output/shims/vm-bmc-virsh" \
  "$source_root/library/bmc/shims/virsh/cmd/vm-bmc-virsh" '-ldflags=-s -w'
bmc_build=$source_root/examples/nico-local/bmc
install -m 0755 "$source_root/library/bmc/output/shims/vm-bmc-virsh" "$bmc_build/dante-vm-bmc-virsh"
PKR_VAR_nico_bmc_arch="$NICO_LOCAL_HOST_ARCH" \
PKR_VAR_nico_bmc_virsh_binary="$bmc_build/dante-vm-bmc-virsh" \
  native_image -t "nico-local/bmc-$NICO_LOCAL_HOST_ARCH" "$bmc_build"
arm_image -t library/ubuntu-24.04-arm64:latest "$source_root/library/roots/ubuntu-24.04-arm64/build"
dante_vm_build_helper arm64 "$source_root/library/dpu/output/shims/nico-hardware-shim" \
  "$source_root/library/dpu/shims/nvue/cmd/nico-hardware-shim" '-ldflags=-s -w'
dante_vm_build_helper arm64 "$source_root/library/dpu/output/shims/nico-flint" \
  "$source_root/library/dpu/shims/flint/cmd/nico-flint" '-ldflags=-s -w'
backend_cc=${DPU_CC:-aarch64-linux-gnu-gcc}
DANTE_VM_HELPER_CGO=1 CC="$backend_cc" dante_vm_build_helper arm64 \
  "$source_root/library/dpu/output/shims/mlx5-backend" "$source_root/devices/mlx5/cmd/mlx5-backend"
for binary in nico-hardware-shim nico-flint mlx5-backend; do
  install -m 0755 "$source_root/library/dpu/output/shims/$binary" "$source_root/library/dpu/build/dante-$binary"
done
arm_image -t library/dpu:latest "$source_root/library/dpu/build"
export PKR_VAR_nico_local_mft_package=$NICO_LOCAL_MFT_ARM64_DEB
arm_image -t nico-local-dpf/dpu-os "$example/dpu"
arm_image -t nico-local-dpf/dpu-target "$example/dpu-target"
for name in dpu host; do
  output=$runtime/inputs/$name-image.vmi
  rm -f -- "$output"
  "$VM_BIN" --state-dir "$VM_STATE_DIR" image export --flatten "nico-local-dpf/$name-os" --output "$output"
done
for binary in bmc-proxy dhcp-relay registry-proxy installer-media; do
  build_binary "$NICO_LOCAL_IMAGE_ARCH" "$binary"
  install -m 0755 "$runtime/inputs/$binary" "$runtime/bin/$binary"
done
for binary in firmware-installer host-firmware-installer; do
  install -m 0755 "$runtime/inputs/$binary" "$runtime/boot-artifacts/$binary"
done
dante_vm_build_helper "$NICO_LOCAL_IMAGE_ARCH" "$runtime/boot-artifacts/nico-local-tftpd" "$lab/cmd/nico-local-tftpd/main.go"
dante_vm_build_helper "$NICO_LOCAL_IMAGE_ARCH" "$runtime/bin/oci-append" "$lab/cmd/nico-local-oci-append/main.go"
if [[ $NICO_LOCAL_IMAGE_ARCH == amd64 ]]; then
  install -d "$runtime/boot-artifacts/x86_64"
  container=$(docker create "$DANTE_DPF_HOST_PXE_IMAGE")
  trap 'docker rm "$container" >/dev/null' EXIT
  for artifact in ipxe.efi scout.efi scout.squashfs; do
    docker cp "$container:/x86_64/$artifact" "$runtime/boot-artifacts/x86_64/$artifact"
  done
  docker rm "$container" >/dev/null
  trap - EXIT
fi
"$lab/build-pxe-artifacts.sh"
"$lab/publish-dpu-image.sh" "$runtime/inputs/dpu-image.vmi" "$runtime/inputs/host-image.vmi"

# Reuse a supplied validated CNI package, or build the pinned CNI source.
cni_cache=$DANTE_DPF_ARTIFACTS/cni
if [[ ! -f $runtime/cni/.complete ]]; then
  cni_output=$(mktemp -d "$DANTE_DPF_ARTIFACTS/cni-build.XXXXXXXX")
  if [[ -n $DANTE_DPF_CNI_INPUT ]]; then
    for file in cni-image.id cni-image.ref cni-image.tar.gz; do
      test -s "$DANTE_DPF_CNI_INPUT/$file"
      cp "$DANTE_DPF_CNI_INPUT/$file" "$cni_output/$file"
    done
  elif dante_dpf_restore_cni "$cni_output"; then
    :
  else
    cache_status=$?
    [[ $cache_status == 3 ]] || exit "$cache_status"
    cni_base=nvcr.io/nvidia/doca/ovs-cni-plugin@sha256:162caeb599709a48bd847beadd9ea158b657158b64a7313ef9d9ea8862ead41e
    dante_dpf_pull_public_cni "$cni_base"
    container=$(docker create --platform linux/arm64 "$cni_base" /bin/true)
    trap 'docker rm "$container" >/dev/null' EXIT
    docker cp "$container:/source-code.tar.gz" "$runtime/inputs/cni-source.tar.gz"
    docker rm "$container" >/dev/null
    trap - EXIT
    "$example/cni-image/build-linked.sh" "$runtime/inputs/cni-source.tar.gz" "$cni_output"
    "$example/cni-image/build-image.sh" "$cni_output"
    dante_dpf_publish_cni "$cni_output"
  fi
  "$example/cni-image/publish.sh" "$cni_output"
  touch "$cni_output/.complete"
  test ! -e "$cni_cache" || { echo 'incomplete CNI package exists; retain it for inspection' >&2; exit 1; }
  mv "$cni_output" "$cni_cache"
else
  "$example/cni-image/publish.sh" "$runtime/cni"
fi
PKR_VAR_nico_host_arch="$NICO_LOCAL_HOST_ARCH" PKR_VAR_nico_bmc_arch="$NICO_LOCAL_HOST_ARCH" \
  "$VM_BIN" --state-dir "$VM_STATE_DIR" stack build -f "$example/vm.yaml"
