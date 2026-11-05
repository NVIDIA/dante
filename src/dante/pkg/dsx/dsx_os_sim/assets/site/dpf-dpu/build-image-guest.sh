#!/bin/sh
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
#
# Customize the DPF DPU image builder guest (root, as a systemd unit; inputs in /tmp/dsx-dpf): what a BlueField BFB
# installs, without anything NICo or DPF install themselves.
set -eu
export DEBIAN_FRONTEND=noninteractive NEEDRESTART_SUSPEND=1
inputs=/tmp/dsx-dpf

# Noble in place from the Ubuntu ports mirror, as for the DANTE-topology DPU image.
# Mirrors (UBUNTU_PORTS_URL, DEBIAN_URL) from build-vmctl-images.sh.
. /tmp/dsx-dpf/mirrors.env
cat >/etc/apt/sources.list.d/ubuntu.sources <<APT
Types: deb
URIs: ${UBUNTU_PORTS_URL}/
Suites: noble noble-updates noble-security
Components: main universe restricted multiverse
Signed-By: /usr/share/keyrings/ubuntu-archive-keyring.gpg
APT
rm -f /etc/apt/sources.list
printf '%s\n' 'Acquire::Retries "5";' 'Acquire::http::Timeout "120";' 'Acquire::https::Timeout "120";' \
  'Acquire::Languages "none";' >/etc/apt/apt.conf.d/80-dsx-bounded-fetch
apt-get update -q
metas=$(dpkg-query -W -f '${db:Status-Abbrev} ${Package}\n' | awk '$1 == "ii" &&
  $2 ~ /^linux-(image-|headers-)?(generic|virtual)(-hwe-22\.04)?$/ { print $2 }')
# shellcheck disable=SC2086 # one package per word
[ -z "$metas" ] || apt-mark hold $metas
apt-get dist-upgrade -y -q -o Dpkg::Options::=--force-confold -o Dpkg::Options::=--force-confdef
set --
while IFS= read -r package; do set -- "$@" "$package"; done <"$inputs/ubuntu-packages.lock"
apt-get install -y -q --no-install-recommends -o Dpkg::Options::=--force-confold \
  -o Dpkg::Options::=--force-confdef "$@"
# shellcheck disable=SC1091
. /etc/os-release
[ "$VERSION_CODENAME" = noble ] || { echo "DPF DPU image is $VERSION_CODENAME, not noble" >&2; exit 1; }

dante=$inputs/dante
mkdir -p "$dante"
# DANTE's nico_dpf base and dpu trees, packed by build-vmctl-images.sh.
tar -xzf "$inputs/dante-nico-dpf.tar.gz" -C "$dante"

# The emulated mlx5's guest side (DANTE nico_dpf base/provision.sh): a private software OVS that wires the backend's
# TAPs to the virtio transports, kept apart from the DOCA OVS that DPF configures.
install -d -m 0755 /opt/mlx5-ovs/bin
for tool in ovs-vswitchd ovsdb-server ovsdb-tool ovs-vsctl ovs-ofctl ovs-appctl; do
  install -m 0755 "$(command -v "$tool")" "/opt/mlx5-ovs/bin/$tool"
done
install -m 0644 /usr/share/openvswitch/vswitch.ovsschema /opt/mlx5-ovs/vswitch.ovsschema
# The vendor mlx5 driver, MFT and mlnx-iproute2 from the DOCA repository, by SHA-256, for kernel 6.8.0-146.
bash "$dante/base/build/install-mlx5-driver.sh"
install -d -m 0755 /usr/src/mlx5-packet-dma-1.0
install -m 0644 "$inputs"/mlx5-packet-dma/* /usr/src/mlx5-packet-dma-1.0/
packet_kernel=$(sed -n 's/^kernel=//p' /usr/share/vm/dpu-driver)
dkms add -m mlx5-packet-dma -v 1.0
dkms build -m mlx5-packet-dma -v 1.0 -k "$packet_kernel"
dkms install -m mlx5-packet-dma -v 1.0 -k "$packet_kernel"
printf '%s\n' mlx5_core fwctl >/etc/modules-load.d/vm-dpu.conf
install -d -m 0755 /usr/local/bin /usr/local/libexec
install -m 0755 "$inputs/mlx5-backend" /usr/local/bin/mlx5-backend
install -m 0755 "$dante/base/mlx5-backend-start" "$dante/base/mlx5-backend-network" "$dante/base/mlx5-ovsdb-prepare" \
  /usr/local/libexec/
install -m 0644 "$dante/base/mlx5-backend.service" "$dante/base/mlx5-ovs.service" "$dante/base/mlx5-ovsdb.service" \
  "$dante/base/vm-dpu-mst.service" /etc/systemd/system/
systemctl enable mlx5-backend.service vm-dpu-mst.service
# DANTE's unit first deletes a legacy /dev/mst fixture; with no /dev/mst at all that find fails the unit, mst start
# never runs, and NICo's DPU agent finds no /dev/mst/*_pciconf0 to query.
install -d -m 0755 /etc/systemd/system/vm-dpu-mst.service.d
cat >/etc/systemd/system/vm-dpu-mst.service.d/10-dsx-no-fixture.conf <<'UNIT'
[Service]
ExecStartPre=
ExecStartPre=-/usr/bin/find /dev/mst -maxdepth 1 -type f -name mt41692_pciconf0 -empty -delete
UNIT

# BFB contents (DANTE nico_dpf dpu/Image.pkr.hcl): containerd with kubeadm/kubelet/kubectl (kubelet stays off until
# DPF's dpu-agent joins the node), DOCA OVS, bf-release's loopback-only CNI bootstrap, the kernel modules HBN and DPF's
# telemetry load, port naming and switchdev for p0/p1.
# The builder still runs the jammy kernel, so its fwctl check targets the image kernel; first-boot checks the class.
grep -qx 'modprobe fwctl' "$dante/dpu/install-kubernetes.sh"
sed -i -e "s|^modprobe fwctl\$|modinfo -k $packet_kernel fwctl >/dev/null|" -e '/^test -d \/sys\/class\/fwctl$/d' \
  "$dante/dpu/install-kubernetes.sh"
# Kubernetes pinned to the published image's packages, from pkgs.k8s.io signed by its release key.
printf 'Package: kubeadm kubelet kubectl\nPin: version 1.34.12-1.1\nPin-Priority: 1001\n' >/etc/apt/preferences.d/dsx-kubernetes
NICO_LOCAL_KUBERNETES_MINOR=v1.34 sh "$dante/dpu/install-kubernetes.sh"
gpg --show-keys --with-colons /etc/apt/keyrings/kubernetes-apt-keyring.gpg |
  grep -qx 'fpr:::::::::DE15B14486CD377B9E876E1A234654DA9A296436:'
[ "$(dpkg-query -W -f '${Version}\n' kubeadm kubelet kubectl | sort -u)" = 1.34.12-1.1 ]
sh "$dante/dpu/install-doca-openvswitch.sh"
install -d -m 0755 /etc/systemd/system/ovs-vswitchd.service.d /etc/cni/net.d
install -m 0644 "$dante/dpu/20-nico-doca.conf" /etc/systemd/system/ovs-vswitchd.service.d/20-nico-doca.conf
# DANTE's DOCA OVS bounds for the emulated mlx5 (bounded HWS action memory, no CT ASO), set before every start.
cat >/etc/systemd/system/ovs-vswitchd.service.d/30-dsx-emulated-mlx5.conf <<'UNIT'
[Service]
ExecStartPre=/usr/bin/ovs-vsctl --no-wait set Open_vSwitch . other_config:hw-offload-ct-size=0 other_config:flow-limit=128
UNIT
test -x /opt/cni/bin/loopback
install -m 0644 "$dante/dpu/99-loopback.conf" /etc/cni/net.d/99-loopback.conf
install -m 0644 "$dante/dpu/nico-local-dpf.modules.conf" /etc/modules-load.d/nico-local-dpf.conf
install -m 0644 "$dante/dpu/nico-local-dpf.tmpfiles.conf" /etc/tmpfiles.d/nico-local-dpf.conf
install -m 0644 "$dante/dpu/00-vm-nico-host.network" "$dante/dpu/00-vm-nico-pf.network" /etc/systemd/network/
install -m 0755 "$dante/dpu/nico-local-native-network" /usr/local/libexec/nico-local-native-network
# DANTE requires it from its hardware-init check; here it only runs at boot.
sed 's/^RequiredBy=nico-local-hardware-init.service$/WantedBy=multi-user.target/' \
  "$dante/dpu/nico-local-native-network.service" >/etc/systemd/system/nico-local-native-network.service
systemctl enable nico-local-native-network.service
# GRO merges VXLAN/TCP bursts past the emulated device's mailbox MTU.
install -m 0755 "$dante/dpu/disable-gro.py" /usr/local/libexec/nico-local-disable-gro
install -m 0644 "$dante/dpu/nico-local-disable-gro.service" "$dante/dpu/nico-local-disable-gro.timer" /etc/systemd/system/
systemctl enable nico-local-disable-gro.timer

# The simulator's own pieces: first-boot port naming and the BFB-install seed.
install -m 0755 "$inputs/first-boot.sh" /usr/local/libexec/vm-first-boot
install -m 0644 "$inputs/vm-nico-node-bootstrap.service" /etc/systemd/system/vm-nico-node-bootstrap.service
install -m 0755 "$inputs/dpf-seed.sh" /usr/local/libexec/dsx-dpf-seed
install -m 0644 "$inputs/dpf-seed.service" /etc/systemd/system/dsx-dpf-seed.service
systemctl enable vm-nico-node-bootstrap.service dsx-dpf-seed.service
install -m 0600 "$inputs/60-dsx-oob-net0.yaml" /etc/netplan/60-dsx-oob-net0.yaml
install -m 0644 "$inputs/99-vm-dpu-uart.cfg" /etc/default/grub.d/99-vm-dpu-uart.cfg
update-grub
printf 'network: {config: disabled}\n' >/etc/cloud/cloud.cfg.d/99-disable-network-config.cfg
rm -f /etc/netplan/50-cloud-init.yaml
systemctl mask systemd-networkd-wait-online.service

# Provenance: every installed package and version.
dpkg-query -W -f '${Package}=${Version}\n' | LC_ALL=C sort >/usr/share/vm/dpf-dpu-packages
apt-get clean
rm -rf /var/lib/apt/lists/* "$inputs"
sync
