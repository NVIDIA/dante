#!/bin/sh
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
#
# The vmctl guest contract for the NVKE node image (csc-host with csc_host_os: nvke): node-first-boot.sh's SSH key
# and endpoint addressing, with a static management address and default route (ENDPOINT_MANAGEMENT_ADDRESS,
# ENDPOINT_MANAGEMENT_GATEWAY) and the node name (VM_NODE_NAME).

set -eu

. /etc/vm/environment
# A published disk never retains its builder's SSH authorization.
if [ -n "${VM_SSH_AUTHORIZED_KEY:-}" ]; then
  case "$VM_SSH_AUTHORIZED_KEY" in
    ssh-ed25519\ *) ;;
    *) echo "VM_SSH_AUTHORIZED_KEY must be an Ed25519 SSH public key" >&2; exit 1 ;;
  esac
  install -d -o vm -g vm -m 0700 /home/vm/.ssh
  authorized_keys=/home/vm/.ssh/authorized_keys
  if [ -L "$authorized_keys" ] || { [ -e "$authorized_keys" ] && [ ! -f "$authorized_keys" ]; }; then
    echo "$authorized_keys must be a regular file" >&2
    exit 1
  fi
  # This hook can run on every boot. An instance's first boot replaces any keys
  # the disk carries; later boots keep keys added since and add the key once.
  instance=$(cat /var/lib/cloud/data/instance-id 2>/dev/null || :)
  instance_file=/home/vm/.ssh/.vm-first-boot-instance
  key_file=$(mktemp /home/vm/.ssh/.authorized_keys.XXXXXX)
  trap 'rm -f "$key_file"' EXIT
  if [ -f "$instance_file" ] && [ "$(cat "$instance_file")" = "$instance" ] && [ -f "$authorized_keys" ]; then
    awk 1 "$authorized_keys" >"$key_file"
  fi
  grep -qxF "$VM_SSH_AUTHORIZED_KEY" "$key_file" || printf '%s\n' "$VM_SSH_AUTHORIZED_KEY" >>"$key_file"
  chown vm:vm "$key_file"
  chmod 0600 "$key_file"
  mv "$key_file" "$authorized_keys"
  # Record the instance last, so an interrupted first boot replaces the keys again.
  key_file=$(mktemp /home/vm/.ssh/.vm-first-boot-instance.XXXXXX)
  printf '%s\n' "$instance" >"$key_file"
  mv "$key_file" "$instance_file"
  trap - EXIT
fi
: "${ENDPOINT_MAC:?ENDPOINT_MAC is required}"
: "${ENDPOINT_ADDRESS:?ENDPOINT_ADDRESS is required}"
ENDPOINT_INTERFACE=${ENDPOINT_INTERFACE:-fabric0}

interface_for_mac() {
  wanted=$(printf '%s' "$1" | tr 'A-F' 'a-f')
  for address_file in /sys/class/net/*/address; do
    [ "$(cat "$address_file")" = "$wanted" ] || continue
    basename "$(dirname "$address_file")"
    return 0
  done
  return 1
}

configure_static() {
  mac=$1
  name=$2
  address=$3
  current=$(interface_for_mac "$mac") || {
    echo "interface with MAC $mac was not found" >&2
    exit 1
  }
  if [ "$current" != "$name" ]; then
    ip link set dev "$current" down
    ip link set dev "$current" name "$name"
  fi
  ip address flush dev "$name"
  ip address add "$address" dev "$name"
  ip link set dev "$name" up
}

configure_static "$ENDPOINT_MAC" "$ENDPOINT_INTERFACE" "$ENDPOINT_ADDRESS"
if [ -n "${ENDPOINT_MANAGEMENT_MAC:-}" ]; then
  : "${ENDPOINT_MANAGEMENT_MAC:?ENDPOINT_MANAGEMENT_MAC is required}"
  management_interface=$(interface_for_mac "$ENDPOINT_MANAGEMENT_MAC") || {
    echo "management interface with MAC $ENDPOINT_MANAGEMENT_MAC was not found" >&2
    exit 1
  }
  if [ "$management_interface" != admin0 ]; then
    ip link set dev "$management_interface" down
    ip link set dev "$management_interface" name admin0
  fi
  ip link set dev admin0 up
  if [ -e /sys/class/net/admin0/master ]; then
    # A later boot after the CSC bootstrap: NKE has moved admin0 and its address onto an OVS bridge, which keeps them.
    :
  elif [ -z "${ENDPOINT_MANAGEMENT_ADDRESS:-}" ]; then
    # The NVKE node image has no DHCP client outside netplan: csc-host's management address is static.
    echo "ENDPOINT_MANAGEMENT_ADDRESS is required" >&2
    exit 1
  else
    ip address flush dev admin0
    ip address add "$ENDPOINT_MANAGEMENT_ADDRESS" dev admin0
    if [ -n "${ENDPOINT_MANAGEMENT_GATEWAY:-}" ]; then
      ip route replace default via "$ENDPOINT_MANAGEMENT_GATEWAY" dev admin0
    fi
  fi
fi

# The node name the CSC bootstrap uses. cloud-init keeps it from then on (preserve_hostname).
if [ -n "${VM_NODE_NAME:-}" ]; then
  case "$VM_NODE_NAME" in
    *[!a-z0-9-]* | -* | *-) echo "VM_NODE_NAME is not a valid host name: $VM_NODE_NAME" >&2; exit 1 ;;
  esac
  hostnamectl set-hostname "$VM_NODE_NAME"
  if grep -q '^127\.0\.1\.1[[:space:]]' /etc/hosts; then
    sed -i "s/^127\.0\.1\.1[[:space:]].*/127.0.1.1 $VM_NODE_NAME/" /etc/hosts
  else
    printf '127.0.1.1 %s\n' "$VM_NODE_NAME" >>/etc/hosts
  fi
  printf 'preserve_hostname: true\n' >/etc/cloud/cloud.cfg.d/99-dsx-node-name.cfg
fi

touch /run/vm-nico-local-node-ready
