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
export GOWORK=off GOTOOLCHAIN=go1.26.7 GOFLAGS=-buildvcs=false
export VM_BIN=$work/bin/vm VM_STATE_DIR=$work/state
export DANTE_DPF_SOURCE
DANTE_DPF_SOURCE=$(mktemp -d "$work/source.XXXXXXXX")
python3 "$script_dir/prepare-sources.py" --repository "$repository" --output "$DANTE_DPF_SOURCE" --report "$work/reports/source-preparation.json"
python3 - "$VM_STATE_DIR/.vm.cfg" "$registry" "$publish" <<'PY'
import json
from pathlib import Path
import re
import sys
path, registry, publish = sys.argv[1:]
if not re.fullmatch(r"[a-z0-9][a-z0-9.-]*(?::[0-9]+)?(?:/[a-z0-9]+(?:[._-]+[a-z0-9]+)*)+", registry):
    raise SystemExit("registry must name a registry and namespace, without credentials, scheme, tag or digest")
Path(path).write_text("artifact-registry: " + json.dumps(registry) + "\nartifact-publish: " + publish + "\n")
PY
(
  cd "$repository/src/vm"
  CGO_ENABLED=1 GOOS=linux GOARCH=arm64 go build -mod=readonly -trimpath -buildvcs=false -o "$VM_BIN" ./cmd/vm
)
# Discover this private project's configuration for every vmctl invocation.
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
  for helper in flint firmware-media hardware-init host-link vf-link ovsdb-proxy platform-detect firmware-installer host-firmware-installer tenant-bgp bmc-proxy dhcp-relay registry-proxy installer-media ovs-cni; do
    dante_vm_build_helper "$architecture" "$output/$helper" "$DANTE_DPF_SOURCE/examples/nico-local-dpf/src/$helper"
  done
  dante_vm_build_helper "$architecture" "$output/nico-hardware-shim" "$DANTE_DPF_SOURCE/library/dpu/shims/nvue/cmd/nico-hardware-shim" '-ldflags=-s -w'
  dante_vm_build_helper "$architecture" "$output/nico-flint" "$DANTE_DPF_SOURCE/library/dpu/shims/flint/cmd/nico-flint" '-ldflags=-s -w'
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
if len(selected) != 2 or any(entry["metadata"]["platform"]["architecture"] != "arm64" or not entry["metadata"].get("build_input_hash") for entry in selected):
    raise SystemExit("native package metadata is incomplete or has the wrong architecture")
for entry in selected:
    library = root / "state/device-packages" / entry["digest"].removeprefix("sha256:") / "device.so"
    data = library.read_bytes()
    if "sha256:" + hashlib.sha256(data).hexdigest() != entry["metadata"]["library"]["digest"] or len(data) < 20 or data[:6] != b"\x7fELF\x02\x01" or struct.unpack_from("<H", data, 18)[0] != 183:
        raise SystemExit("native library digest or ELF architecture mismatch: " + str(library))
(root / "reports/build.json").write_text(json.dumps({"registry": sys.argv[2], "publication_enabled": sys.argv[3] == "true", "devices": selected, "executables": outputs}, indent=2) + "\n")
PY
printf 'Verified build report: %s/reports/build.json\n' "$work"
