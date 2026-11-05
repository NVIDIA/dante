#!/bin/sh
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
#
# The simulator's BFB install, DPU side: with DPF's bf.cfg on a DPFSEED medium (the DPU BMC proxy), reset what a
# reinstall clears and hand bf.cfg's dpf.cfg and user-data to cloud-init, as a BFB's fresh OS would.
set -eu

state=/var/lib/dsx-dpf-seed
device=$(blkid -L DPFSEED 2>/dev/null) || exit 0
media=$(mktemp -d) work=$(mktemp -d)
trap 'umount "$media" 2>/dev/null || true; rmdir "$media"; rm -rf "$work"' EXIT
mount -o ro "$device" "$media"
config=$media/bf.cfg
[ -s "$config" ] || { echo "dsx-dpf-seed: $device has no bf.cfg" >&2; exit 1; }
digest=$(sha256sum "$config" | cut -c1-64)
if [ "$(cat "$state/applied" 2>/dev/null || true)" = "$digest" ]; then
  echo "dsx-dpf-seed: bf.cfg $digest is already applied"
  exit 0
fi

# Print one bf.cfg heredoc body: the lines after its exact header, up to its EOF line.
heredoc() {
  HEADER=$1 awk '$0 == ENVIRON["HEADER"] { inside = 1; next } inside && $0 == "EOF" { exit } inside { print }' "$config"
}
heredoc 'cat << \EOF > /mnt/etc/cloud/cloud.cfg.d/dpf.cfg' >"$work/dpf.cfg"
heredoc 'cat << \EOF > /mnt/var/lib/cloud/seed/nocloud-net/user-data' >"$work/user-data"
[ -s "$work/dpf.cfg" ] && [ -s "$work/user-data" ] || {
  echo "dsx-dpf-seed: bf.cfg lacks DPF's dpf.cfg or user-data" >&2
  exit 1
}

# What a reinstall clears, and the bootstrap static addressing, so oob_net0 leases from NICo by DPF's netplan. The
# containerd image store stays, so a reprovision does not pull every DPF image again.
rm -rf /etc/kubernetes /var/lib/kubelet /var/lib/cni /var/lib/hbn /etc/openvswitch/conf.db
rm -f /etc/systemd/network/05-dsx-*.network
find /etc/cni/net.d -mindepth 1 ! -name 99-loopback.conf -exec rm -rf {} +
systemd-tmpfiles --create /etc/tmpfiles.d/nico-local-dpf.conf
cloud-init clean --logs

install -d -m 0755 /etc/cloud/cloud.cfg.d /var/lib/cloud/seed/nocloud-net "$state"
install -m 0644 "$work/dpf.cfg" /etc/cloud/cloud.cfg.d/dpf.cfg
install -m 0600 "$work/user-data" /var/lib/cloud/seed/nocloud-net/user-data
printf 'instance-id: dsx-dpf-%s\nlocal-hostname: dpu\n' "$digest" >/var/lib/cloud/seed/nocloud-net/meta-data
# Read the seed directory only, not the vmctl config drive (its environment is already on disk).
printf 'datasource_list: [NoCloud]\ndatasource:\n  NoCloud:\n    fs_label: null\n' \
  >/etc/cloud/cloud.cfg.d/90-dsx-dpf-datasource.cfg
printf '%s\n' "$digest" >"$state/applied"
echo "dsx-dpf-seed: applied DPF bf.cfg $digest"
