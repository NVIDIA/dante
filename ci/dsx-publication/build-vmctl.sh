#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail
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
"$VM_BIN" --state-dir "$VM_STATE_DIR" devices build "$DANTE_DPF_SOURCE/devices/mlx5/cmd/mlx5-device" | tee "$work/reports/mlx5.digest"
"$VM_BIN" --state-dir "$VM_STATE_DIR" devices build "$DANTE_DPF_SOURCE/devices/power_reset_controller" | tee "$work/reports/power_reset_controller.digest"
"$VM_BIN" --state-dir "$VM_STATE_DIR" devices list --json > "$work/reports/devices.json"
# shellcheck disable=SC1091
source "$DANTE_DPF_SOURCE/dante/helper-cache.sh"
for architecture in arm64 amd64; do
  output="$work/bin/linux-$architecture"
  for helper in flint firmware-media hardware-init host-link vf-link ovsdb-proxy platform-detect firmware-installer host-firmware-installer tenant-bgp bmc-proxy dhcp-relay registry-proxy installer-media ovs-cni; do
    dante_vm_build_helper "$architecture" "$output/$helper" "$DANTE_DPF_SOURCE/examples/nico-local-dpf/src/$helper"
  done
  dante_vm_build_helper "$architecture" "$output/mlx5-control" "$DANTE_DPF_SOURCE/devices/mlx5/cmd/mlx5-control"
  dante_vm_build_helper "$architecture" "$output/nico-hardware-shim" "$DANTE_DPF_SOURCE/library/dpu/shims/nvue/cmd/nico-hardware-shim" '-ldflags=-s -w'
  dante_vm_build_helper "$architecture" "$output/nico-flint" "$DANTE_DPF_SOURCE/library/dpu/shims/flint/cmd/nico-flint" '-ldflags=-s -w'
  dante_vm_build_helper "$architecture" "$output/vm-bmc-virsh" "$DANTE_DPF_SOURCE/library/bmc/shims/virsh/cmd/vm-bmc-virsh" '-ldflags=-s -w'
  dante_vm_build_helper "$architecture" "$output/nico-local-tftpd" "$DANTE_DPF_SOURCE/library/nico/lab/cmd/nico-local-tftpd/main.go"
  dante_vm_build_helper "$architecture" "$output/oci-append" "$DANTE_DPF_SOURCE/library/nico/lab/cmd/nico-local-oci-append/main.go"
done
# The DPU guest remains ARM64 when its host and native device packages are AMD64.
DANTE_VM_HELPER_CGO=1 CC="$backend_cc" dante_vm_build_helper arm64 \
  "$work/bin/linux-arm64/mlx5-backend" "$DANTE_DPF_SOURCE/devices/mlx5/cmd/mlx5-backend"
DANTE_VM_HELPER_CGO=1 CC="$backend_amd64_cc" dante_vm_build_helper amd64 \
  "$work/bin/linux-amd64/mlx5-backend" "$DANTE_DPF_SOURCE/devices/mlx5/cmd/mlx5-backend"
python3 "$script_dir/vmctl-artifacts.py" verify "$work" "$registry" "$host_arch"
# Build guest-independent blank disks once for the bundle, covering both guest
# architectures. OS/bootstrap images have additional scenario prerequisites.
if [[ $host_arch == amd64 ]]; then
  python3 "$script_dir/build-blank-disks.py" "$repository" "$work"
fi
export VMCTL_QEMU_JOBS=${VMCTL_QEMU_JOBS:-$(nproc)}
python3 "$script_dir/build-native-qemu.py" "$repository" "$work" "$registry"
