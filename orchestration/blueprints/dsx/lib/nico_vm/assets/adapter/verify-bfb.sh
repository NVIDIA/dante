#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail
if [[ ${DANTE_DPF_VENDOR_BMC:-false} == true ]]; then
  pin=$DANTE_DPF_SOURCE/dante/stock-bfb.json
  expected=$(jq -er .sha256 "$pin")
  [[ $(<"$NICO_LOCAL_DPU_IMAGE_METADATA_DIR/top-hash") == "sha256:$expected" ]]
  bash "$DANTE_DPF_SOURCE/dante/wait-bfb.sh"
fi
for ((index=1; index<=NICO_LOCAL_HOST_COUNT; index++)); do
  if [[ ${DANTE_DPF_VENDOR_BMC:-false} == true ]]; then
    # Vendor firmware does not expose a Linux BMC shell. Check the installed
    # DPU release and the pinned image selected by the DPF control plane.
    expected_os=$(jq -er .versions.os "$pin")
    "${VM_BIN:?}" shell "nico-local-dpf-dpu-$index" -- cat /etc/os-release | grep -F -- "$expected_os"
    continue
  fi
  "${VM_BIN:?}" shell "nico-local-dpf-dpu-bmc-$index" -- sudo python3 - <<'PY'
import hashlib
import json
from pathlib import Path

pin = json.loads(Path('/usr/share/nico-local/rshim/stock-bfb.json').read_text())
media = Path('/var/lib/dsx-dpf-install/stock.bfb')
if not Path('/dev/rshim0/boot').is_char_device():
    raise SystemExit('missing BMC RShim device')
checksum = hashlib.sha256()
with media.open('rb') as stream:
    for chunk in iter(lambda: stream.read(1048576), b''):
        checksum.update(chunk)
if checksum.hexdigest() != pin['sha256']:
    raise SystemExit('installed BFB differs from the pinned image')
print(f'Installed unchanged vendor BFB: {checksum.hexdigest()}')
PY
done
