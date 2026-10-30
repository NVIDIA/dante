#!/bin/sh
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -eu
trap 'printf "%s\n" "VM-BEHAVIORAL-DPU/1 ERROR" >/dev/console' EXIT
. /etc/vm/nico-local-defaults
. /etc/vm/environment
: "${NICO_KUBERNETES_SERVICE_CIDR:?required deployment service CIDR}"
: "${NICO_BOOTSTRAP_SERVICE_CIDR:?required bootstrap service CIDR}"
: "${NICO_BOOTSTRAP_SERVICE_GATEWAY:?required bootstrap service gateway}"

DPU_CONTROL_MODE=${DPU_CONTROL_MODE:-dpf}
[ "$DPU_CONTROL_MODE" = dpf ] || {
  echo "unsupported DPU_CONTROL_MODE: $DPU_CONTROL_MODE (expected dpf)" >&2
  exit 1
}

. /usr/local/libexec/vm-interface-discovery
. /usr/local/libexec/vm-machine-interface-id

rename_interface() {
  current=$1
  target=$2
  [ "$current" = "$target" ] && return 0
  ip link set dev "$current" down
  ip link set dev "$current" name "$target"
}

append_environment() {
  while [ "$#" -gt 0 ]; do
    name=$1
    value=$2
    shift 2
    case "$value" in
      *[!A-Za-z0-9_./,:=@-]*)
        echo "unsafe value for $name" >&2
        exit 1
        ;;
    esac
    printf '%s=%s\n' "$name" "$value"
  done >>/etc/vm/environment
  chmod 0600 /etc/vm/environment
}

admin_interface=$(interface_for_pci_slot 00:03.0) || {
  echo "DPU admin interface was not found in PCI slot 3" >&2
  exit 1
}
fabric_interface=$(interface_for_pci_slot 00:04.0) || {
  echo "DPU fabric interface was not found in PCI slot 4" >&2
  exit 1
}
DPU_ADMIN_MAC=$(cat "/sys/class/net/$admin_interface/address")
DPU_FABRIC_MAC=$(cat "/sys/class/net/$fabric_interface/address")
DPU_HOST_MAC=$(host_link_mac "$DPU_FACTORY_MAC")
host_interface=$(interface_for_mac "$DPU_HOST_MAC") || {
  echo "DPU host interface was not found by its configured MAC" >&2
  exit 1
}
DPU_SERIAL=$(cat /sys/class/dmi/id/product_serial)

DPU_SECOND_UPLINK_MAC=$(secondary_fabric_mac "$DPU_FACTORY_MAC")
second_fabric_interface=$(interface_for_mac "$DPU_SECOND_UPLINK_MAC") || {
  echo "DPU second fabric interface was not found by its configured MAC" >&2
  exit 1
}

rename_interface "$host_interface" host0
rename_interface "$fabric_interface" fabric0

systemctl start openvswitch-switch
ip link set dev host0 up
ip link set dev fabric0 up

: "${NICO_DPF_REGISTRY:?NICO_DPF_REGISTRY is required in DPF mode}"
: "${NICO_SITE_ADMIN_PREFIX:?NICO_SITE_ADMIN_PREFIX is required in DPF mode}"
: "${NICO_SITE_BMC_GATEWAY:?NICO_SITE_BMC_GATEWAY is required in DPF mode}"
: "${DPU_FACTORY_MAC:?DPU_FACTORY_MAC is required in DPF mode}"
: "${NICO_CORE_API:?NICO_CORE_API is required in DPF mode}"
: "${NICO_PXE_URL:?NICO_PXE_URL is required in DPF mode}"
case "$NICO_DPF_REGISTRY" in
  *[!A-Za-z0-9.:-]*|'') echo "invalid NICO_DPF_REGISTRY" >&2; exit 1 ;;
esac
rename_interface "$admin_interface" oob_net0
rename_interface fabric0 p0virt
rename_interface "$second_fabric_interface" p1virt
ip link set dev oob_net0 up
ip link set dev p0virt up
ip link set dev p1virt up
# systemd reads its EnvironmentFile, not this shell's local variables.
# Publish the SMBIOS serial for services consuming DPU identity.
append_environment DPU_SERIAL "$DPU_SERIAL"
# Cloud-init may just have written hardware service drop-ins.
systemctl daemon-reload
systemctl restart nico-local-hardware-init.service
# Virtio interfaces carry the external fabric transport; native mlx5 owns p0/p1.
# Native HBN/FRR own loopbacks, BGP, routing, and VXLAN encapsulation.
ip address flush dev p0virt
ip link set dev p0virt mtu 9216
ip address flush dev p1virt
ip link set dev p1virt mtu 9216
cat >/etc/systemd/network/00-vm-nico-admin.link <<EOF
[Match]
MACAddress=$DPU_ADMIN_MAC

[Link]
Name=oob_net0
EOF
cat >/etc/systemd/network/00-vm-nico-fabric.link <<EOF
[Match]
MACAddress=$DPU_FABRIC_MAC

[Link]
Name=p0virt
EOF
cat >/etc/systemd/network/00-vm-nico-fabric-secondary.link <<EOF
[Match]
MACAddress=$DPU_SECOND_UPLINK_MAC

[Link]
Name=p1virt
EOF
cat >/etc/systemd/network/00-vm-nico-host.link <<EOF
[Match]
MACAddress=$DPU_HOST_MAC

[Link]
Name=host0
EOF
cat >/etc/systemd/network/00-vm-nico-fabric.network <<EOF
[Match]
Name=p0 p1 p0virt p1virt

[Network]
DHCP=no
LinkLocalAddressing=no
IPv6AcceptRA=no

[Link]
MTUBytes=9216
EOF
cat >/etc/systemd/network/01-vm-nico-admin.network <<EOF
[Match]
Name=oob_net0

[Network]
DHCP=ipv4
LinkLocalAddressing=ipv6
IPv6LinkLocalAddressGenerationMode=eui64
KeepConfiguration=yes

[DHCPv4]
ClientIdentifier=mac
UseRoutes=no

[Route]
Destination=$NICO_KUBERNETES_SERVICE_CIDR
Scope=link
Metric=1024

[Route]
Destination=$NICO_SITE_ADMIN_PREFIX
Gateway=$NICO_SITE_BMC_GATEWAY
Metric=1024

# Control-plane service VIPs are routed by the control-plane node.
# OOB bootstrap must work before the HBN fabric is initialized.
[Route]
Destination=$NICO_BOOTSTRAP_SERVICE_CIDR
Gateway=$NICO_BOOTSTRAP_SERVICE_GATEWAY
Metric=1024
EOF
systemctl restart systemd-networkd
/usr/local/libexec/nico-local-configure-kubelet-node-ip
install -d -m 0755 "/etc/containerd/certs.d/$NICO_DPF_REGISTRY"
cat >"/etc/containerd/certs.d/$NICO_DPF_REGISTRY/hosts.toml" <<EOF
server = "http://$NICO_DPF_REGISTRY"

[host."http://$NICO_DPF_REGISTRY"]
  capabilities = ["pull", "resolve"]
  skip_verify = true
EOF
install -d -m 0755 /etc/containerd/conf.d
cat >/etc/containerd/conf.d/20-nico-local-registry.toml <<'EOF'
version = 3

[plugins.'io.containerd.cri.v1.images'.registry]
  config_path = '/etc/containerd/certs.d'
EOF
systemctl restart containerd.service
if [ -z "${DPU_MACHINE_INTERFACE_ID:-}" ]; then
  DPU_MACHINE_INTERFACE_ID=$(
    curl --fail --silent --show-error \
      --retry 12 --retry-all-errors --retry-delay 2 --connect-timeout 5 \
      "${NICO_PXE_URL%/}/api/v0/cloud-init/user-data" |
      nico_machine_interface_id_from_user_data
  ) || {
    echo "DPU machine interface ID could not be resolved from NICo" >&2
    exit 1
  }
fi
append_environment \
  DPU_HOST_MAC "$DPU_HOST_MAC" \
  DPU_ADMIN_MAC "$DPU_ADMIN_MAC" \
  DPU_FACTORY_MAC "$DPU_FACTORY_MAC" \
  DPU_FABRIC_MAC "$DPU_FABRIC_MAC" \
  DPU_SECOND_UPLINK_MAC "$DPU_SECOND_UPLINK_MAC" \
  DPU_CONTROL_MODE "$DPU_CONTROL_MODE" \
  DPU_MACHINE_INTERFACE_ID "$DPU_MACHINE_INTERFACE_ID" \
  NICO_CORE_API "$NICO_CORE_API" \
  NICO_DPF_REGISTRY "$NICO_DPF_REGISTRY" \
  NICO_PXE_URL "$NICO_PXE_URL" \
  NICO_SITE_ADMIN_PREFIX "$NICO_SITE_ADMIN_PREFIX" \
  NICO_SITE_BMC_GATEWAY "$NICO_SITE_BMC_GATEWAY"
install -d -m 0755 /etc/forge
cat >/etc/forge/config.toml <<EOF
[machine]
interface-id = "$DPU_MACHINE_INTERFACE_ID"
EOF
/usr/local/libexec/run-nico-dpu-scout

: > /run/vm-behavioral-dpu-ready
printf "%s\n" "VM-BEHAVIORAL-DPU/1 READY" >/dev/console
trap - EXIT
