#!/bin/sh
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

set -eu

. /etc/vm/environment
# A published disk never retains its builder's SSH authorization.
if [ -n "${VM_SSH_AUTHORIZED_KEY:-}" ]; then
  case "$VM_SSH_AUTHORIZED_KEY" in
    ssh-ed25519\ *) ;;
    *) echo "VM_SSH_AUTHORIZED_KEY must be an Ed25519 SSH public key" >&2; exit 1 ;;
  esac
  install -d -o vm -g vm -m 0700 /home/vm/.ssh
  key_file=$(mktemp /home/vm/.ssh/.authorized_keys.XXXXXX)
  printf '%s\n' "$VM_SSH_AUTHORIZED_KEY" >"$key_file"
  chown vm:vm "$key_file"
  chmod 0600 "$key_file"
  mv "$key_file" /home/vm/.ssh/authorized_keys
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
  if [ -n "${ENDPOINT_MANAGEMENT_ADDRESS:-}" ]; then
    ip address flush dev admin0
    ip address add "$ENDPOINT_MANAGEMENT_ADDRESS" dev admin0
  elif [ "${ENDPOINT_MANAGEMENT_DHCP:-false}" = true ]; then
    dhclient -4 -nw admin0
  else
    echo "ENDPOINT_MANAGEMENT_ADDRESS or ENDPOINT_MANAGEMENT_DHCP=true is required" >&2
    exit 1
  fi
fi

touch /run/vm-nico-local-node-ready
