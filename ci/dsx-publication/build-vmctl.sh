#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail

build_vmctl_devices() {
  local source_root=$1 work_root=$2
  local name package rom_script rom_directory key index
  local -a names=(mlx5 power_reset_controller)
  local -a packages=(devices/mlx5/cmd/mlx5-device devices/power_reset_controller)
  for name in mlx5-direct mlx5-device-uefi; do
    package="devices/mlx5/cmd/$name"
    if [[ -f $source_root/$package/main.go ]]; then
      packages+=("$package")
      if [[ $name == mlx5-device-uefi ]]; then names+=(mlx5-uefi); else names+=("$name"); fi
    fi
  done
  printf '[]\n' > "$work_root/reports/firmware.json"
  if ((${#packages[@]} > 2)); then
    rom_script="$source_root/devices/mlx5/cmd/mlx5-device-uefi/build-rom.sh"
    [[ -f $rom_script ]] || { echo 'Native mlx5 variants require the pinned option-ROM builder.' >&2; return 1; }
    # Keep downloaded iPXE source and intermediates outside the device module:
    # only the generated ROM and its provenance belong in the device key.
    IPXE_BUILD_DIR="$work_root/rom-build" bash "$rom_script"
    rom_directory="$work_root/firmware/mlx5-arm64-option-rom"
    mkdir -p "$rom_directory"
    for name in 15b3a2dc.efirom COPYING.ipxe SOURCE.json; do
      install -m 644 "$source_root/devices/mlx5/internal/optionrom/rom/$name" "$rom_directory/$name"
    done
    key=$("$VM_BIN" --state-dir "$VM_STATE_DIR" artifacts key --input "$rom_directory" --arg 'package=mlx5-arm64-option-rom')
    python3 - "$work_root/reports/firmware.json" "$key" "$rom_directory" <<'PY'
import hashlib, json, sys
from pathlib import Path
directory = Path(sys.argv[3])
provenance = json.loads((directory / "SOURCE.json").read_text())
digest = hashlib.sha256((directory / "15b3a2dc.efirom").read_bytes()).hexdigest()
if provenance.get("rom_sha256") != digest or provenance.get("target") != "bin-arm64-efi/15b3a2dc.efirom":
    raise ValueError("Option-ROM output does not match its source provenance")
Path(sys.argv[1]).write_text(json.dumps([{
    "name": "mlx5-arm64-option-rom", "input_key": sys.argv[2], "platform": "uefi/arm64",
    "sha256": digest, "provenance": provenance,
}], indent=2) + "\n")
PY
    "$VM_BIN" --state-dir "$VM_STATE_DIR" artifacts push --kind firmware --key "$key" --directory "$rom_directory"
  fi
  for ((index=0; index<${#packages[@]}; index++)); do
    "$VM_BIN" --state-dir "$VM_STATE_DIR" devices build "$source_root/${packages[index]}" | tee "$work_root/reports/${names[index]}.digest"
  done
  "$VM_BIN" --state-dir "$VM_STATE_DIR" devices list --json > "$work_root/reports/devices.json"
}

build_vmctl_helpers() {
  local source_root=$1 output_root=$2 arm64_cc=$3 amd64_cc=$4
  local architecture output helper main package
  # These packages are required by both supported deployment generations.
  # Older snapshots also include replaced networking tools; discover those
  # from the verified source rather than requiring removed packages on dev.
  for helper in firmware-media hardware-init firmware-installer host-firmware-installer \
    tenant-bgp bmc-proxy dhcp-relay registry-proxy installer-media; do
    [[ -f $source_root/examples/nico-local-dpf/src/$helper/main.go ]] || {
      echo "Required vmctl helper source is missing: $helper" >&2; return 1;
    }
  done
  for architecture in arm64 amd64; do
    output="$output_root/linux-$architecture"
    for main in "$source_root"/examples/nico-local-dpf/src/*/main.go; do
      package=${main%/main.go}
      helper=${package##*/}
      [[ $helper =~ ^[a-z0-9]+(-[a-z0-9]+)*$ ]] || {
        echo "Invalid vmctl helper package name: $helper" >&2; return 1;
      }
      dante_vm_build_helper "$architecture" "$output/$helper" "$package"
    done
    dante_vm_build_helper "$architecture" "$output/mlx5-control" "$source_root/devices/mlx5/cmd/mlx5-control"
    dante_vm_build_helper "$architecture" "$output/nico-hardware-shim" "$source_root/library/dpu/shims/nvue/cmd/nico-hardware-shim" '-ldflags=-s -w'
    dante_vm_build_helper "$architecture" "$output/nico-flint" "$source_root/library/dpu/shims/flint/cmd/nico-flint" '-ldflags=-s -w'
    dante_vm_build_helper "$architecture" "$output/vm-bmc-virsh" "$source_root/library/bmc/shims/virsh/cmd/vm-bmc-virsh" '-ldflags=-s -w'
    dante_vm_build_helper "$architecture" "$output/nico-local-tftpd" "$source_root/library/nico/lab/cmd/nico-local-tftpd/main.go"
    dante_vm_build_helper "$architecture" "$output/oci-append" "$source_root/library/nico/lab/cmd/nico-local-oci-append/main.go"
  done
  # Guest helpers cover both architectures even when built on a native host
  # of the other architecture. Only these backends require a C compiler.
  DANTE_VM_HELPER_CGO=1 CC="$arm64_cc" dante_vm_build_helper arm64 \
    "$output_root/linux-arm64/mlx5-backend" "$source_root/devices/mlx5/cmd/mlx5-backend"
  DANTE_VM_HELPER_CGO=1 CC="$amd64_cc" dante_vm_build_helper amd64 \
    "$output_root/linux-amd64/mlx5-backend" "$source_root/devices/mlx5/cmd/mlx5-backend"
}

# Allow the catalog to be exercised independently of daemon/build setup.
if [[ ${BASH_SOURCE[0]} != "$0" ]]; then return 0; fi

repository=${1:?Publisher source is required}
work=${2:?Build directory is required}
registry=${3:?NGC repository is required}
script_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
[[ $(uname -s) == Linux ]] || { echo 'vmctl builds require Linux.' >&2; exit 1; }
case $(uname -m) in aarch64) host_arch=arm64 ;; x86_64) host_arch=amd64 ;; *) exit 1 ;; esac
[[ $host_arch == "${DSX_VMCTL_ARCH:?}" ]] || { echo 'Runner architecture differs from the workflow matrix.' >&2; exit 1; }
backend_cc=${DPU_CC:-aarch64-linux-gnu-gcc}
backend_amd64_cc=${AMD64_CC:-x86_64-linux-gnu-gcc}
for tool in go python3 gcc g++ sha256sum install "$backend_cc" "$backend_amd64_cc"; do command -v "$tool" >/dev/null || { echo "Missing build tool: $tool" >&2; exit 1; }; done
mkdir -p "$work/bin" "$work/reports" "$work/state"
export GOWORK=off GOTOOLCHAIN=go1.26.7 GOFLAGS=-buildvcs=false
export VM_BIN="$work/bin/vm" VM_STATE_DIR="$work/state"
export DANTE_DPF_SOURCE="$work/source"
python3 "$repository/ci/vmctl-artifacts/prepare-sources.py" --repository "$repository" \
  --output "$DANTE_DPF_SOURCE" --report "$work/reports/source-preparation.json"
python3 - "$VM_STATE_DIR/.vm.cfg" "$registry" <<'PY'
import json, sys
from pathlib import Path
Path(sys.argv[1]).write_text("artifact-registry: " + json.dumps(sys.argv[2]) + "\nartifact-publish: true\n")
PY
(
  cd "$repository/src/vm"
  CGO_ENABLED=1 GOOS=linux GOARCH="$host_arch" go build -mod=readonly -trimpath -buildvcs=false -o "$VM_BIN" ./cmd/vm
  CGO_ENABLED=1 GOOS=linux GOARCH="$host_arch" go build -mod=readonly -trimpath -buildvcs=false -o "$work/bin/vm-library" ./cmd/vm-library
)
# Device/image commands use a daemon. Keep it in this run, without installing
# systemd services or starting the guest BMC/vsock listener.
export XDG_RUNTIME_DIR XDG_CONFIG_HOME="$work/config" XDG_STATE_HOME="$work/user-state"
# Unix-domain socket names are limited to 108 bytes; avoid the long build path.
XDG_RUNTIME_DIR=$(mktemp -d "${RUNNER_TEMP:?}/dsvm.XXXXXXXX")
mkdir -m 700 "$XDG_CONFIG_HOME" "$XDG_STATE_HOME"
"$VM_BIN" daemon --command-only >"$work/reports/daemon.log" 2>&1 &
daemon_pid=$!
cleanup_daemon() {
  local result=$?
  trap - EXIT
  kill -TERM "$daemon_pid" 2>/dev/null || true
  wait "$daemon_pid" 2>/dev/null || true
  rm -rf -- "$XDG_RUNTIME_DIR"
  exit "$result"
}
trap cleanup_daemon EXIT
for ((attempt=0; attempt<100; attempt++)); do
  [[ ! -S $XDG_RUNTIME_DIR/vm/daemon.sock ]] || break
  kill -0 "$daemon_pid" 2>/dev/null || { cat "$work/reports/daemon.log" >&2; exit 1; }
  sleep 0.1
done
[[ -S $XDG_RUNTIME_DIR/vm/daemon.sock ]] || { echo 'Private vmctl daemon did not start.' >&2; exit 1; }
cd "$VM_STATE_DIR"
build_vmctl_devices "$DANTE_DPF_SOURCE" "$work"
# shellcheck disable=SC1091
source "$DANTE_DPF_SOURCE/dante/helper-cache.sh"
build_vmctl_helpers "$DANTE_DPF_SOURCE" "$work/bin" "$backend_cc" "$backend_amd64_cc"
python3 "$script_dir/vmctl-artifacts.py" verify "$work" "$registry" "$host_arch"
# Build guest-independent blank disks once for the bundle, covering both guest
# architectures. OS/bootstrap images have additional scenario prerequisites.
if [[ $host_arch == amd64 ]]; then
  python3 "$script_dir/build-blank-disks.py" "$repository" "$work"
fi
export VMCTL_QEMU_JOBS=${VMCTL_QEMU_JOBS:-$(nproc)}
python3 "$script_dir/build-native-qemu.py" "$repository" "$work" "$registry"
