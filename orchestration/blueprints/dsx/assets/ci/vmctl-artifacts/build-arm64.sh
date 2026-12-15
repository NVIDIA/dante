#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail

usage() {
  cat <<'EOF'
Usage: build-arm64.sh --work-dir DIRECTORY [--registry REGISTRY/NAMESPACE] [--publish] [--amd64-tools]
Build vmctl, the two native NICo devices, and the Go helper artifacts on Linux ARM64.
Default registry: nvcr.io/0494871591892252/devtech-core
Registry writes require --publish. Authentication comes from external DOCKER_CONFIG.
DPU_CC selects the ARM64 C compiler for mlx5-backend (default: aarch64-linux-gnu-gcc).
--amd64-tools additionally cross-compiles the pure-Go guest tools for AMD64.
The script does not install host services, build VM disks, or deploy VMs.
EOF
}

work='' registry=nvcr.io/0494871591892252/devtech-core publish=false amd64=false
while (($#)); do
  case $1 in
    --work-dir|--registry)
      [[ $# -ge 2 && -n $2 ]] || { usage >&2; exit 2; }
      if [[ $1 == --work-dir ]]; then work=$2; else registry=$2; fi
      shift 2 ;;
    --publish) publish=true; shift ;;
    --amd64-tools) amd64=true; shift ;;
    -h|--help) usage; exit 0 ;;
    *) usage >&2; exit 2 ;;
  esac
done
[[ -n $work ]] || { usage >&2; exit 2; }
[[ $(uname -s) == Linux && $(uname -m) == aarch64 ]] || { echo 'A Linux ARM64 build host is required.' >&2; exit 1; }
backend_cc=${DPU_CC:-aarch64-linux-gnu-gcc}
for tool in go python3 gcc g++ sha256sum install "$backend_cc"; do command -v "$tool" >/dev/null || { echo "Required build tool is missing: $tool" >&2; exit 1; }; done
script_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd -P)
repository=$(cd -- "$script_dir/../.." && pwd -P)
mkdir -p -- "$work"
work=$(cd -- "$work" && pwd -P)
mkdir -p "$work/bin" "$work/reports" "$work/state"
export GOWORK=off GOTOOLCHAIN=go1.26.10 GOFLAGS=-buildvcs=false
export VM_BIN=$work/bin/vm VM_STATE_DIR=$work/state
export DANTE_DPF_SOURCE
DANTE_DPF_SOURCE=$(mktemp -d "$work/source.XXXXXXXX")
python3 "$script_dir/prepare-sources.py" --repository "$repository" --output "$DANTE_DPF_SOURCE" --report "$work/reports/source-preparation.json"
[[ $registry =~ ^[a-z0-9][a-z0-9.-]*(:[0-9]+)?(/[a-z0-9]+([._-]+[a-z0-9]+)*)+$ ]] || {
  echo "Invalid registry namespace" >&2; exit 1;
}
vm_source=$(mktemp -d "$work/release.XXXXXXXX")
(
  bash "$repository/ci/vmctl-artifacts/fetch-release.sh" "$vm_source/vmctl"
  cd "$vm_source/vmctl"
  CGO_ENABLED=1 GOOS=linux GOARCH=arm64 go build -mod=readonly -trimpath -buildvcs=false -o "$VM_BIN" ./cmd/vm
)
# Device/image commands use a daemon. Keep it in this run, without installing
# systemd services or starting the guest BMC/vsock listener.
export XDG_RUNTIME_DIR XDG_CONFIG_HOME="$work/config" XDG_STATE_HOME="$work/user-state"
# Unix-domain socket names are limited to 108 bytes; avoid the long build path.
XDG_RUNTIME_DIR=$(mktemp -d "${TMPDIR:-/tmp}/dsvm.XXXXXXXX")
mkdir -pm 700 "$XDG_CONFIG_HOME" "$XDG_STATE_HOME"
"$VM_BIN" daemon --command-only >"$work/reports/daemon.log" 2>&1 &
daemon_pid=$!
cleanup_daemon() {
  local result=$?
  trap - EXIT
  kill -TERM "$daemon_pid" 2>/dev/null || true
  wait "$daemon_pid" 2>/dev/null || true
  rm -rf -- "$XDG_RUNTIME_DIR" "$vm_source"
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
# shellcheck source=src/dante/pkg/dsx/nico_vm/assets/adapter/helper-cache.sh
source "$DANTE_DPF_SOURCE/dante/helper-cache.sh"
architectures=(arm64)
if [[ $amd64 == true ]]; then architectures+=(amd64); fi
for architecture in "${architectures[@]}"; do
  output=$work/bin/linux-$architecture
  for helper in host-firmware-installer tenant-bgp bmc-proxy dhcp-relay registry-proxy; do
    dante_vm_build_helper "$architecture" "$output/$helper" "$DANTE_DPF_SOURCE/examples/nico-local-dpf/src/$helper"
  done
  dante_vm_build_helper "$architecture" "$output/vm-bmc-virsh" "$DANTE_DPF_SOURCE/library/bmc/shims/virsh/cmd/vm-bmc-virsh" '-ldflags=-s -w'
  dante_vm_build_helper "$architecture" "$output/nico-local-tftpd" "$DANTE_DPF_SOURCE/library/nico/lab/cmd/nico-local-tftpd/main.go"
  dante_vm_build_helper "$architecture" "$output/oci-append" "$DANTE_DPF_SOURCE/library/nico/lab/cmd/nico-local-oci-append/main.go"
done
# Match DANTE's DPU build: mlx5-backend uses CGO and always targets ARM64.
DANTE_VM_HELPER_CGO=1 CC="$backend_cc" dante_vm_build_helper arm64 \
  "$work/bin/linux-arm64/mlx5-backend" "$DANTE_DPF_SOURCE/devices/mlx5/cmd/mlx5-backend"
python3 - "$work" "$registry" "$publish" <<'PY'
import hashlib
import json
from pathlib import Path
import struct
import sys
root = Path(sys.argv[1])
outputs = []
for path in sorted((root / "bin").rglob("*")):
    if not path.is_file():
        continue
    data = path.read_bytes()
    expected = 62 if path.parent.name == "linux-amd64" else 183
    if len(data) < 20 or data[:6] != b"\x7fELF\x02\x01" or struct.unpack_from("<H", data, 18)[0] != expected:
        raise SystemExit("unexpected executable architecture: " + str(path))
    outputs.append({"path": str(path.relative_to(root)), "architecture": "amd64" if expected == 62 else "arm64", "sha256": hashlib.sha256(data).hexdigest()})
devices = json.loads((root / "reports/devices.json").read_text())
digests = {(root / ("reports/" + name + ".digest")).read_text().strip() for name in ("mlx5", "power_reset_controller")}
selected = [entry for entry in devices if entry["digest"] in digests]
if len(selected) != 2 or any(entry["metadata"]["platform"]["architecture"] != "arm64" for entry in selected):
    raise SystemExit("native package metadata is incomplete or has the wrong architecture")
for entry in selected:
    library = root / "state/device-packages" / entry["digest"].removeprefix("sha256:") / "device.so"
    data = library.read_bytes()
    if "sha256:" + hashlib.sha256(data).hexdigest() != entry["metadata"]["library"]["digest"] or len(data) < 20 or data[:6] != b"\x7fELF\x02\x01" or struct.unpack_from("<H", data, 18)[0] != 183:
        raise SystemExit("native library digest or ELF architecture mismatch: " + str(library))
(root / "reports/build.json").write_text(json.dumps({"registry": sys.argv[2], "publication_enabled": sys.argv[3] == "true", "devices": selected, "executables": outputs}, indent=2) + "\n")
PY
if [[ $publish == true ]]; then
  python3 "$repository/ci/dsx-publication/vmctl-artifacts.py" standalone "$work" "$registry" "${DOCKER_CONFIG:-$HOME/.docker}/config.json"
fi
printf 'Verified build report: %s/reports/build.json\n' "$work"
