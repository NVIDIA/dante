#!/bin/sh
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
#
# vmctl's guest contract for the NVKE node image (/usr/local/libexec/vm-first-boot, run on each boot by
# vm-nico-node-bootstrap.service): the same contract as dsx-site's node image (node-first-boot.sh), on an image that
# has netplan and systemd-networkd but no dhclient. It sets no site values: Kubernetes, SPIRE and the node's
# identity are configured later by the NVKE bootstrap.
#   VM_SSH_AUTHORIZED_KEY        the vm user's key
#   ENDPOINT_MAC, ENDPOINT_ADDRESS, ENDPOINT_INTERFACE (host0 by default)
#   ENDPOINT_MANAGEMENT_MAC      renamed admin0, with ENDPOINT_MANAGEMENT_ADDRESS or ENDPOINT_MANAGEMENT_DHCP=true
#   VM_NODE_NAME                 the host name; default nvke-node-<last 6 hex digits of the management MAC>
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
  # An instance's first boot replaces any keys the disk carries; later boots keep keys added since.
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
  key_file=$(mktemp /home/vm/.ssh/.vm-first-boot-instance.XXXXXX)
  printf '%s\n' "$instance" >"$key_file"
  mv "$key_file" "$instance_file"
  trap - EXIT
fi
: "${ENDPOINT_MAC:?ENDPOINT_MAC is required}"
: "${ENDPOINT_ADDRESS:?ENDPOINT_ADDRESS is required}"
ENDPOINT_INTERFACE=${ENDPOINT_INTERFACE:-host0}

interface_for_mac() {
  wanted=$(printf '%s' "$1" | tr 'A-F' 'a-f')
  for address_file in /sys/class/net/*/address; do
    [ "$(cat "$address_file")" = "$wanted" ] || continue
    basename "$(dirname "$address_file")"
    return 0
  done
  return 1
}

rename_interface() {
  current=$(interface_for_mac "$1") || {
    echo "interface with MAC $1 was not found" >&2
    exit 1
  }
  if [ "$current" != "$2" ]; then
    ip link set dev "$current" down
    ip link set dev "$current" name "$2"
  fi
  ip link set dev "$2" up
}

rename_interface "$ENDPOINT_MAC" "$ENDPOINT_INTERFACE"
ip address flush dev "$ENDPOINT_INTERFACE"
ip address add "$ENDPOINT_ADDRESS" dev "$ENDPOINT_INTERFACE"

management_mac=
if [ -n "${ENDPOINT_MANAGEMENT_MAC:-}" ]; then
  management_mac=$(printf '%s' "$ENDPOINT_MANAGEMENT_MAC" | tr 'A-F' 'a-f')
  rename_interface "$management_mac" admin0
  if [ -n "${ENDPOINT_MANAGEMENT_ADDRESS:-}" ]; then
    ip address flush dev admin0
    ip address add "$ENDPOINT_MANAGEMENT_ADDRESS" dev admin0
  elif [ "${ENDPOINT_MANAGEMENT_DHCP:-false}" = true ]; then
    # No dhclient here: DHCP through netplan and networkd. The file is the one dsx-site's guest network script
    # replaces when it gives admin0 a static address (99_config.yaml), so admin0 never has two netplan stanzas.
    if [ ! -e /etc/netplan/99_config.yaml ]; then
      umask 077
      cat >/etc/netplan/50-vm-library.yaml <<NETPLAN
network:
  version: 2
  ethernets:
    admin0:
      match:
        macaddress: "$management_mac"
      set-name: admin0
      dhcp4: true
      dhcp6: false
NETPLAN
      netplan generate
      netplan apply
    fi
  else
    echo "ENDPOINT_MANAGEMENT_ADDRESS or ENDPOINT_MANAGEMENT_DHCP=true is required" >&2
    exit 1
  fi
fi

name=${VM_NODE_NAME:-}
if [ -z "$name" ]; then
  suffix=$(printf '%s' "${management_mac:-$ENDPOINT_MAC}" | tr -d ':' | tail -c 6)
  name="nvke-node-$suffix"
fi
case "$name" in
  *[!a-z0-9-]* | -* | *-) echo "VM_NODE_NAME must be a DNS label: $name" >&2; exit 1 ;;
esac
if [ "$(hostname)" != "$name" ]; then
  hostnamectl set-hostname "$name"
fi
if grep -q '^127\.0\.1\.1[[:space:]]' /etc/hosts; then
  sed -i "s/^127\.0\.1\.1[[:space:]].*/127.0.1.1 $name/" /etc/hosts
else
  printf '127.0.1.1 %s\n' "$name" >>/etc/hosts
fi

touch /run/vm-nico-local-node-ready
