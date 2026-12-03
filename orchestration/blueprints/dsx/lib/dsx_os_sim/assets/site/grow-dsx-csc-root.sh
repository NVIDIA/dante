#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
#
# Grow csc-host's root disk online to DSX_CSC_ROOT_GIB (default 256): NKE and NICo boot staging fill the
# image's 8 GiB root. Resizes the running disk through QEMU's QMP socket, then growpart + resize2fs in
# the guest; no reboot. Idempotent. Runs as the operator on the outer host. DSX_CSC_ROOT_LAYOUT=lvm grows the NVKE
# node image's LVM root instead of the first partition.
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
if [[ ${DSX_CSC_ROOT_LAYOUT:-partition} == lvm ]]; then
  # The NVKE node image (csc_host_os: nvke): root is the LVM volume ubuntu-vg/ubuntu-lv on the third partition.
  # The image's own tools (sgdisk, parted, LVM), as its first-boot growth uses. The root must then fill all but the
  # EFI and boot partitions (under 3 GiB) of the disk.
  "$vm" shell "$guest" -- sudo bash -s "$size_gib" <<'GUEST'
set -Eeuo pipefail
size_gib=$1
udevadm settle
sgdisk -e /dev/vda >/dev/null
parted -s /dev/vda resizepart 3 100%
partprobe /dev/vda 2>/dev/null || true
udevadm settle
pvresize /dev/vda3 >/dev/null
if [[ $(vgs --noheadings -o vg_free_count ubuntu-vg | tr -d ' ') != 0 ]]; then
  lvextend -l +100%FREE /dev/ubuntu-vg/ubuntu-lv >/dev/null
fi
resize2fs /dev/mapper/ubuntu--vg-ubuntu--lv >/dev/null 2>&1
root_gib=$(($(df -B1 --output=size / | tail -1 | tr -d ' ') / 1024 / 1024 / 1024))
((root_gib >= size_gib * 9 / 10)) || { echo "csc-host's LVM root is ${root_gib} GiB, not about ${size_gib} GiB" >&2; exit 1; }
GUEST
else
  "$vm" shell "$guest" -- sudo sh -c 'udevadm settle; growpart /dev/vda 1 >/dev/null || true; resize2fs /dev/vda1 >/dev/null' </dev/null
fi
echo "$guest root: $("$vm" shell "$guest" -- df -h --output=size / </dev/null | tail -1 | tr -d ' ')"
