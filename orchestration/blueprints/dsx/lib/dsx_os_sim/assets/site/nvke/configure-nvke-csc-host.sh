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
  if [[ -z $(blkid -o value -s TYPE "/dev/$disk" || true) ]]; then
    mkfs.ext4 -q -L nvke-data "/dev/$disk"
  fi
  [[ $(blkid -o value -s LABEL "/dev/$disk") == nvke-data ]] || { echo "/dev/$disk holds another file system" >&2; exit 1; }
  install -d -m 0755 "$mount_root"
  grep -q "^LABEL=nvke-data " /etc/fstab || echo "LABEL=nvke-data $mount_root ext4 defaults,nofail 0 2" >>/etc/fstab
  mount "$mount_root"
fi
for dir in "${dirs[@]}"; do
  target=/var/lib/$dir
  findmnt -n "$target" >/dev/null && continue
  # Only an empty directory is moved onto the volume: nothing may be hidden under the mount.
  if [[ -d $target && -n $(ls -A "$target") ]]; then
    echo "$target is not empty; left on the root disk" >&2
    exit 1
  fi
  install -d -m 0755 "$mount_root/$dir" "$target"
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
