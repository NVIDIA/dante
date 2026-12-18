#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
#
# Grow csc-host's root disk to DSX_CSC_ROOT_GIB (default 256): NKE and NICo boot staging fill the image's 8 GiB
# root. A virtio root is resized while it runs, through QEMU's QMP socket. QEMU's NVMe controller does not allow a
# live resize (it unshares the resize permission), so an NVMe root is resized with qemu-img while csc-host is stopped,
# then started again; if that fails, the script starts it again, and a later run starts a csc-host it finds stopped.
# Then growpart + resize2fs (or the LVM steps) run in the guest. Idempotent. Runs as the operator on the outer host.
# DSX_CSC_ROOT_LAYOUT=lvm grows the NVKE node image's LVM root instead of the first partition.
set -Eeuo pipefail
readonly guest=csc-host
readonly vm=${VM_BIN:-${DSX_SITE_OPERATOR_HOME:-$HOME}/vm}
readonly size_gib=${DSX_CSC_ROOT_GIB:-256}

machine=$("$vm" inspect "$guest" </dev/null |
  python3 -c 'import json,sys; machine = json.load(sys.stdin); print(machine["id"], machine.get("state") or "-")')
read -r id state <<<"$machine"
qmp_socket_of() { ps -eo args | grep -F -- "$id" | grep -oE -- '-qmp unix:[^,]*' | head -1 | sed 's/-qmp unix://' || true; }
wait_guest() {
  for attempt in {1..60}; do
    "$vm" shell "$guest" -- true </dev/null >/dev/null 2>&1 && return 0
    ((attempt < 60)) || { echo "$guest did not come back after $1" >&2; exit 1; }
    sleep 5
  done
}
qmp_socket=$(qmp_socket_of)
# A run that failed between the stop and the start of an offline resize below left csc-host stopped: start it, and the
# resize runs again if the root is still small.
if [[ ! -S $qmp_socket && $state == stopped ]]; then
  echo "$guest is stopped, as an interrupted offline root disk resize leaves it: starting it" >&2
  "$vm" start "$guest" </dev/null >/dev/null
  wait_guest "its start"
  qmp_socket=$(qmp_socket_of)
fi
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

[[ $size_gib =~ ^[1-9][0-9]*$ ]] || { echo "invalid DSX_CSC_ROOT_GIB: $size_gib" >&2; exit 1; }
target=$((size_gib * 1024 * 1024 * 1024))

# The whole disk under the guest's root file system (virtio vdX or NVMe nvmeXnY) and the size the guest sees, in bytes,
# then the smallest other data disk and its size (- 0 without one). Neither vmctl's config drive (CIDATA) nor inserted
# install media (an ISO 9660 image, such as the OS ISO a reimage leaves in the virtual drive) is a data disk.
guest_root() {
  "$vm" shell "$guest" -- sudo bash -s <<'GUEST'
set -Eeuo pipefail
udevadm settle
# -s walks up from the root file system, an LVM volume or a partition, to its whole disk.
source=$(findmnt -no SOURCE /)
disk=$(lsblk -srno NAME,TYPE "$source" | awk '$2 == "disk" { print $1; exit }')
[[ -n $disk ]] || { echo "root disk not found" >&2; exit 1; }
# Process substitution hides a failed lsblk and could mistake an unknown data disk for no disk.
inventory=$(lsblk -bdno NAME,SIZE,TYPE) || { echo "cannot list guest disks" >&2; exit 1; }
[[ -n $inventory ]] || { echo "empty guest disk inventory" >&2; exit 1; }
data=- size=0
while read -r name bytes type; do
  [[ $type == disk && $name != "$disk" ]] || continue
  fstype=$(blkid -o value -s TYPE "/dev/$name" 2>/dev/null || true)
  label=$(blkid -o value -s LABEL "/dev/$name" 2>/dev/null || true)
  [[ $fstype != iso9660 && ${label^^} != CIDATA ]] || continue
  if [[ $data == - ]] || ((bytes < size)); then data=$name size=$bytes; fi
done <<<"$inventory"
echo "$disk $(lsblk -bdno SIZE "/dev/$disk") $data $size $source"
GUEST
}
# The CSC OS installer images the smallest disk: a root as large as the data disk would have a reimage overwrite the
# data disk and leave the old root behind.
read_guest_disks() {
  local root
  root=$(guest_root)
  read -r disk guest_size data data_size root_source <<<"$root"
  [[ $disk =~ ^(vd[a-z]+|nvme[0-9]+n[0-9]+)$ && $guest_size =~ ^[0-9]+$ ]] || { echo "unexpected root disk: $root" >&2; exit 1; }
  [[ $data_size =~ ^[0-9]+$ ]] || { echo "cannot read $guest's data disk size: $data_size" >&2; exit 1; }
  # Growing never shrinks a previously provisioned root, even if the requested size is now smaller.
  if ((data_size > 0 && guest_size >= data_size)); then
    echo "root /dev/$disk ($((guest_size >> 30)) GiB) is not smaller than $guest's data disk /dev/$data ($((data_size >> 30)) GiB):" \
      "the CSC OS installer images the smallest disk" >&2
    exit 1
  fi
}
read_guest_disks
if ((data_size > 0 && target >= data_size)); then
  echo "DSX_CSC_ROOT_GIB=$size_gib is not smaller than $guest's data disk /dev/$data ($((data_size >> 30)) GiB):" \
    "the CSC OS installer images the smallest disk" >&2
  exit 1
fi
size=$(root_size)
[[ $size =~ ^[0-9]+$ ]] || { echo "cannot read $guest's root disk size" >&2; exit 1; }
# The root disk's image file and format, as QEMU opened it.
root_image() {
  qmp '{"execute":"query-block"}' | python3 -c '
import json, sys
for block in json.load(sys.stdin)["return"]:
    if block["device"] == "vm-root-disk":
        print(block["inserted"]["image"]["filename"], block["inserted"]["image"]["format"])'
}
# Starts csc-host again if the script fails while csc-host is stopped for its offline resize.
stopped=0
start_again() {
  ((stopped)) || return 0
  echo "starting $guest again after its failed offline root disk resize" >&2
  "$vm" start "$guest" </dev/null >/dev/null || echo "$guest did not start: the next run starts it" >&2
}
trap start_again EXIT
if ((size < target)); then
  if ! error=$(qmp "{\"execute\":\"block_resize\",\"arguments\":{\"device\":\"vm-root-disk\",\"size\":$target}}" 2>&1 >/dev/null); then
    [[ $error == *"Permission conflict"*resize* ]] || { echo "$guest's root disk resize failed: $error" >&2; exit 1; }
    read -r image format < <(root_image)
    [[ -f $image && $format =~ ^(qcow2|raw)$ ]] || { echo "cannot resize $guest's root image offline: ${image:-?} ${format:-?}" >&2; exit 1; }
    "$vm" stop "$guest" </dev/null >/dev/null || "$vm" kill "$guest" </dev/null >/dev/null
    stopped=1
    qemu-img resize -f "$format" "$image" "$target" >/dev/null
    "$vm" start "$guest" </dev/null >/dev/null
    stopped=0
    wait_guest "its offline root disk resize"
    qmp_socket=$(qmp_socket_of)
    [[ -S $qmp_socket ]] || { echo "no QMP socket for $guest after its restart" >&2; exit 1; }
  fi
  size=$(root_size)
  [[ $size =~ ^[0-9]+$ ]] && ((size >= target)) || { echo "$guest's root disk did not grow" >&2; exit 1; }
fi

read_guest_disks
if ((guest_size < target)); then
  echo "$guest sees a $guest_size-byte root disk /dev/$disk, not $target bytes" >&2
  exit 1
fi

# A topology rerun after reimaging still has the original node image setting. Trust the installed NVKE root too.
if [[ ${DSX_CSC_ROOT_LAYOUT:-partition} == lvm || $root_source == /dev/mapper/ubuntu--vg-ubuntu--lv || $root_source == /dev/ubuntu-vg/ubuntu-lv ]]; then
  # The NVKE node image (csc_host_os: nvke): root is the LVM volume ubuntu-vg/ubuntu-lv on the third partition.
  # The image's own tools (sgdisk, parted, LVM), as its first-boot growth uses. The root must then fill all but the
  # EFI and boot partitions (under 3 GiB) of the disk.
  "$vm" shell "$guest" -- sudo bash -s "$size_gib" "$disk" <<'GUEST'
set -Eeuo pipefail
size_gib=$1 disk=/dev/$2
# An NVMe disk's partitions take a p before their number (nvme0n1p3), a virtio disk's do not (vda3).
[[ $disk =~ [0-9]$ ]] && part=${disk}p3 || part=${disk}3
udevadm settle
sgdisk -e "$disk" >/dev/null
parted -s "$disk" resizepart 3 100%
partprobe "$disk" 2>/dev/null || true
udevadm settle
pvresize "$part" >/dev/null
if [[ $(vgs --noheadings -o vg_free_count ubuntu-vg | tr -d ' ') != 0 ]]; then
  lvextend -l +100%FREE /dev/ubuntu-vg/ubuntu-lv >/dev/null
fi
resize2fs /dev/mapper/ubuntu--vg-ubuntu--lv >/dev/null 2>&1
root_gib=$(($(df -B1 --output=size / | tail -1 | tr -d ' ') / 1024 / 1024 / 1024))
((root_gib >= size_gib * 9 / 10)) || { echo "csc-host's LVM root is ${root_gib} GiB, not about ${size_gib} GiB" >&2; exit 1; }
GUEST
else
  "$vm" shell "$guest" -- sudo bash -s "$disk" <<'GUEST'
set -Eeuo pipefail
disk=/dev/$1
[[ $disk =~ [0-9]$ ]] && part=${disk}p1 || part=${disk}1
udevadm settle
growpart "$disk" 1 >/dev/null || true
resize2fs "$part" >/dev/null
GUEST
fi
echo "$guest root: $("$vm" shell "$guest" -- df -h --output=size / </dev/null | tail -1 | tr -d ' ')"
