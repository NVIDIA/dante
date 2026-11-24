#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
#
# Grow csc-host's root disk online to DSX_CSC_ROOT_GIB (default 256): NKE and NICo boot staging fill the
# image's 8 GiB root. Resizes the running disk through QEMU's QMP socket, then growpart + resize2fs in
# the guest; no reboot. Idempotent. Runs as the operator on the outer host.
set -Eeuo pipefail
readonly guest=csc-host
readonly vm=${VM_BIN:-${DSX_SITE_OPERATOR_HOME:-$HOME}/vm}
readonly size_gib=${DSX_CSC_ROOT_GIB:-256}

id=$("$vm" inspect "$guest" </dev/null | python3 -c 'import json,sys; print(json.load(sys.stdin)["id"])')
qmp_socket=$(ps -eo args | grep -F -- "$id" | grep -oE -- '-qmp unix:[^,]*' | head -1 | sed 's/-qmp unix://' || true)
[[ -S $qmp_socket ]] || { echo "no QMP socket for $guest" >&2; exit 1; }

qmp() {
  python3 - "$qmp_socket" "$1" <<'PY'
import json, socket, sys
path, cmd = sys.argv[1], json.loads(sys.argv[2])
s = socket.socket(socket.AF_UNIX); s.connect(path); f = s.makefile('rw')
def read():
    while True:
        message = json.loads(f.readline())
        if 'event' not in message:
            return message
read(); f.write(json.dumps({"execute": "qmp_capabilities"}) + "\n"); f.flush(); read()
f.write(json.dumps(cmd) + "\n"); f.flush(); reply = read()
if "error" in reply:
    sys.exit(json.dumps(reply["error"]))
print(json.dumps(reply))
PY
}

root_size() {
  qmp '{"execute":"query-block"}' | python3 -c '
import json, sys
for block in json.load(sys.stdin)["return"]:
    if block["device"] == "vm-root-disk":
        print(block["inserted"]["image"]["virtual-size"])'
}

target=$((size_gib * 1024 * 1024 * 1024))
size=$(root_size)
[[ $size =~ ^[0-9]+$ ]] || { echo "cannot read $guest's root disk size" >&2; exit 1; }
if ((size < target)); then
  qmp "{\"execute\":\"block_resize\",\"arguments\":{\"device\":\"vm-root-disk\",\"size\":$target}}" >/dev/null
  size=$(root_size)
  [[ $size =~ ^[0-9]+$ ]] && ((size >= target)) || { echo "$guest's root disk did not grow" >&2; exit 1; }
fi
# The site's node image has its root on /dev/vda1; the NVKE node image on LVM (ubuntu-vg/ubuntu-lv on /dev/vda3).
"$vm" shell "$guest" -- sudo sh -c '
  udevadm settle
  root=$(findmnt -n -o SOURCE /)
  if lvs "$root" >/dev/null 2>&1; then
    pv=$(pvs --noheadings -o pv_name -S vg_name="$(lvs --noheadings -o vg_name "$root" | tr -d " ")" | tr -d " " | head -n 1)
    growpart "/dev/$(lsblk -no PKNAME "$pv")" "$(cat "/sys/class/block/$(basename "$pv")/partition")" >/dev/null || true
    pvresize "$pv" >/dev/null
    lvextend -l +100%FREE "$root" >/dev/null 2>&1 || true
    resize2fs "$root" >/dev/null
  else
    growpart /dev/vda 1 >/dev/null || true
    resize2fs /dev/vda1 >/dev/null
  fi' </dev/null
echo "$guest root: $("$vm" shell "$guest" -- df -h --output=size / </dev/null | tail -1 | tr -d ' ')"
