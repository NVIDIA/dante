#!/bin/sh
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
#
# Customize the DPU image builder guest (runs as root, as a systemd unit): noble in place from
# the Ubuntu ports mirror, the NICo DPU OS packages, DANTE's shim and router image, and the vmctl boot hook.
set -eu
export DEBIAN_FRONTEND=noninteractive NEEDRESTART_SUSPEND=1
# DANTE's DPU runs Ubuntu 24.04 (kernel 6.8, iproute2 6.1): the shim's EVPN needs VXLAN vnifilter and VRFs.
# Mirrors (UBUNTU_PORTS_URL, DEBIAN_URL) from build-vmctl-images.sh.
. /tmp/dsx-site-mirrors.env
cat >/etc/apt/sources.list.d/ubuntu.sources <<APT
Types: deb
URIs: ${UBUNTU_PORTS_URL}/
Suites: noble noble-updates noble-security
Components: main universe restricted multiverse
Signed-By: /usr/share/keyrings/ubuntu-archive-keyring.gpg
APT
rm -f /etc/apt/sources.list
# A stalled mirror transfer otherwise hangs the upgrade.
printf '%s\n' 'Acquire::Retries "5";' 'Acquire::http::Timeout "120";' 'Acquire::https::Timeout "120";' \
  'Acquire::Languages "none";' >/etc/apt/apt.conf.d/80-dsx-bounded-fetch
apt-get update -q
# The lock pins the noble kernel; hold the base's kernel metapackages so the upgrade does not pull another.
metas=$(dpkg-query -W -f '${db:Status-Abbrev} ${Package}\n' | awk '$1 == "ii" &&
  $2 ~ /^linux-(image-|headers-)?(generic|virtual)(-hwe-22\.04)?$/ { print $2 }')
# shellcheck disable=SC2086 # one package per word
[ -z "$metas" ] || apt-mark hold $metas
apt-get dist-upgrade -y -q -o Dpkg::Options::=--force-confold -o Dpkg::Options::=--force-confdef
set --
while IFS= read -r package; do set -- "$@" "$package"; done </tmp/ubuntu-packages.lock
apt-get install -y -q --no-install-recommends -o Dpkg::Options::=--force-confold \
  -o Dpkg::Options::=--force-confdef "$@"
apt-get autoremove -y -q --purge
# The pinned kernel (with linux-modules-extra for vrf) must be the newest, which the firmware boots.
kernel=$(sed -n 's/^linux-image-\([^=]*\)=.*/\1/p' /tmp/ubuntu-packages.lock)
[ "$(find /lib/modules -mindepth 1 -maxdepth 1 -printf '%f\n' | sort -V | tail -n 1)" = "$kernel" ] || {
  echo "the pinned kernel $kernel is not the newest installed kernel" >&2
  exit 1
}
[ -f "/lib/modules/$kernel/kernel/drivers/net/vrf.ko" ] || [ -f "/lib/modules/$kernel/kernel/drivers/net/vrf.ko.zst" ] || {
  echo "linux-modules-extra-$kernel is missing the vrf module" >&2
  exit 1
}
# shellcheck disable=SC1091
. /etc/os-release
[ "$VERSION_CODENAME" = noble ] || { echo "DPU image is $VERSION_CODENAME, not noble" >&2; exit 1; }
printf '%s\n' vrf >/etc/modules-load.d/dsx-vrf.conf

# DANTE's router image (router/Dockerfile) from the Debian mirror, verified by the Debian archive keyring;
# the shim runs it as the DPU's EVPN router and the fabric router guest runs it too.
set --
while IFS= read -r package; do set -- "$@" "$package"; done </tmp/router-packages.lock
work=$(mktemp -d)
mmdebstrap --variant=apt --include="$(IFS=,; printf '%s' "$*")" \
  --keyring=/usr/share/keyrings/debian-archive-keyring.gpg \
  --aptopt='Acquire::Retries "5"' --aptopt='Acquire::https::Timeout "120"' \
  trixie "$work/rootfs.tar" "$DEBIAN_URL"
podman import --change 'CMD ["/bin/sh"]' "$work/rootfs.tar" localhost/nico/nico-local-router:nico-local
rm -rf -- "$work"
podman run --rm --network none localhost/nico/nico-local-router:nico-local dpkg-query -W frr iproute2 nftables

printf 'network: {config: disabled}\n' >/etc/cloud/cloud.cfg.d/99-disable-network-config.cfg
rm -f /etc/netplan/50-cloud-init.yaml
systemctl mask systemd-networkd-wait-online.service
install -d -m 0755 /usr/local/libexec
install -m 0755 /tmp/vm-first-boot /usr/local/libexec/vm-first-boot
install -m 0644 /tmp/vm-nico-node-bootstrap.service /etc/systemd/system/vm-nico-node-bootstrap.service
systemctl enable vm-nico-node-bootstrap.service
# The NICo DPU kit enables the shim once the site's NICo addresses are known.
install -m 0755 /tmp/nico-hardware-shim /usr/local/bin/nico-hardware-shim
install -m 0755 /tmp/nico-flint /usr/local/bin/flint
install -m 0644 /tmp/nico-hardware-shim.service /etc/systemd/system/nico-hardware-shim.service
rm -f /tmp/nico-hardware-shim /tmp/nico-flint /tmp/nico-hardware-shim.service /tmp/*.lock /tmp/vm-first-boot \
  /tmp/dsx-site-mirrors.env \
  /tmp/vm-nico-node-bootstrap.service /tmp/build-dpu-image-guest.sh
sync
