#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
#
# csc-host on the NVKE node image (csc_host_os: nvke): format its data volume (csc-host-data) once and mount it where
# Kubernetes keeps its data, and raise kubelet's pod limit, before the CSC bootstrap installs anything. The image
# itself leaves the volume alone.
# Runs as the operator on the outer host. Idempotent.
set -Eeuo pipefail
readonly guest=csc-host
readonly vm=${VM_BIN:-${DSX_SITE_OPERATOR_HOME:-$HOME}/vm}

"$vm" shell "$guest" -- sudo bash -s <<'GUEST'
set -Eeuo pipefail
mount_root=/var/lib/nvke-data
dirs=(containerd kubelet etcd)
if ! findmnt -n "$mount_root" >/dev/null; then
  # The data volume: the one whole disk of 100 GiB or more with no partitions that is not the root disk or the
  # config drive.
  # The root file system is an LVM volume on a partition: -s walks up to the whole disk under it.
  root_disk=$(lsblk -srno NAME,TYPE "$(findmnt -no SOURCE /)" | awk '$2 == "disk" { print $1; exit }')
  [[ -n $root_disk ]] || { echo "root disk not found" >&2; exit 1; }
  disk=
  while read -r name size type label; do
    [[ $type == disk && $name != "$root_disk" && ${label:-} != CIDATA && ${label:-} != cidata ]] || continue
    ((size >= 100 * 1024 * 1024 * 1024)) || continue
    [[ $(lsblk -no NAME "/dev/$name" | wc -l) == 1 ]] || continue
    [[ -z $disk ]] || { echo "more than one candidate data disk: $disk $name" >&2; exit 1; }
    disk=$name
  done < <(lsblk -bdno NAME,SIZE,TYPE,LABEL)
  [[ -n $disk ]] || { echo "no data disk found" >&2; exit 1; }
  # blkid -p exits 2 when the disk has no signature of that kind; any other failure is a probe error, and a disk
  # that could not be read is never formatted.
  probe() {
    local value rc=0
    value=$(blkid -p -o value -s "$1" "/dev/$disk" </dev/null) || rc=$?
    ((rc == 0 || rc == 2)) || { echo "cannot probe /dev/$disk (blkid exit $rc)" >&2; exit 1; }
    printf '%s' "$value"
  }
  fs_type=$(probe TYPE)
  if [[ -z $fs_type ]]; then
    # Format only a blank disk: one with a partition table is someone else's.
    pt_type=$(probe PTTYPE)
    [[ -z $pt_type ]] || { echo "/dev/$disk has a partition table" >&2; exit 1; }
    mkfs.ext4 -q -F -L nvke-data "/dev/$disk" </dev/null
  fi
  [[ $(blkid -o value -s LABEL "/dev/$disk") == nvke-data ]] || { echo "/dev/$disk holds another file system" >&2; exit 1; }
  install -d -m 0755 "$mount_root"
  grep -q "^LABEL=nvke-data " /etc/fstab || echo "LABEL=nvke-data $mount_root ext4 defaults,nofail 0 2" >>/etc/fstab
  mount "$mount_root"
fi
# The volume outlives csc-host: a destroy without purge keeps it. Kubernetes data that an earlier csc-host left on it
# would meet a fresh root disk, so it is removed before this guest binds the directories for the first time. The
# volume records the machine-id of the guest that owns its data.
owner_file=$mount_root/.dsx-machine-id
machine_id=$(</etc/machine-id)
[[ $machine_id =~ ^[0-9a-f]{32}$ ]] || { echo "invalid machine-id" >&2; exit 1; }
if [[ ! -f $owner_file || $(<"$owner_file") != "$machine_id" ]]; then
  # Every directory is checked before any data is removed.
  for dir in "${dirs[@]}"; do
    findmnt -n "/var/lib/$dir" >/dev/null && { echo "/var/lib/$dir is mounted from a volume of another machine" >&2; exit 1; }
  done
  for dir in "${dirs[@]}"; do
    if [[ -d $mount_root/$dir && -n $(ls -A "$mount_root/$dir") ]]; then
      echo "removing an earlier csc-host's data from the data volume: $dir" >&2
      rm -rf -- "${mount_root:?}/$dir"
    fi
  done
  printf '%s\n' "$machine_id" >"$owner_file"
fi
for dir in "${dirs[@]}"; do
  target=/var/lib/$dir
  findmnt -n "$target" >/dev/null && continue
  # Only an empty directory is moved onto the volume: nothing may be hidden under the mount.
  if [[ -d $target && -n $(ls -A "$target") ]]; then
    echo "$target is not empty; left on the root disk" >&2
    exit 1
  fi
  # The volume's directory takes the owner and mode of the image's directory (etcd's is etcd:etcd 0700).
  if [[ -d $target ]]; then
    read -r owner mode < <(stat -c '%u:%g %a' "$target")
  else
    owner=0:0 mode=755
    install -d -m 0755 "$target"
  fi
  install -d "$mount_root/$dir"
  chown "$owner" "$mount_root/$dir"
  chmod "$mode" "$mount_root/$dir"
  grep -q "^$mount_root/$dir $target " /etc/fstab ||
    echo "$mount_root/$dir $target none bind,nofail,x-systemd.requires-mounts-for=$mount_root 0 0" >>/etc/fstab
  mount "$target"
done
# The CSC runs more than kubelet's default 110 pods on its one node, and the nkectl site spec has no pod limit
# setting. A drop-in that sorts after the package's 10-kubeadm.conf adds the flag; it is in place before the bootstrap
# installs and starts kubelet.
install -d -m 0755 /etc/systemd/system/kubelet.service.d
cat >/etc/systemd/system/kubelet.service.d/90-dsx-sim-max-pods.conf <<'UNIT'
[Service]
ExecStart=
ExecStart=/usr/bin/kubelet $KUBELET_KUBECONFIG_ARGS $KUBELET_CONFIG_ARGS $KUBELET_KUBEADM_ARGS $KUBELET_EXTRA_ARGS --max-pods=220
UNIT
systemctl daemon-reload
df -h --output=source,size,avail,target "$mount_root" | tail -1
for dir in "${dirs[@]}"; do findmnt -no SOURCE,TARGET "/var/lib/$dir"; done
GUEST
echo "PASS $guest data volume mounted for containerd, kubelet and etcd"
