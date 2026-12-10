#!/bin/sh
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
#
# Boot-time settings that dsx-site gives a guest on vmctl's config drive (/etc/vm/environment). The site's guest
# images run it from two units:
#   host-key  (dsx-guest-host-key.service, before sshd): install DSX_GUEST_HOST_KEY, the guest's own Ed25519 SSH host
#             key (base64 of the private key file), in place of the image's key. It removes the other host keys.
#   network   (dsx-guest-network.service, after the first boot hook): apply DSX_GUEST_NETWORK, the arguments of
#             configure-dsx-guest-network.sh ("-" for an empty one), once for each machine.
# A guest without the value keeps what its image has. Never trace this script: the environment holds a private key.
set -eu

readonly environment="${DSX_GUEST_ENVIRONMENT:-/etc/vm/environment}"
readonly ssh_dir="${DSX_GUEST_SSH_DIR:-/etc/ssh}"
readonly state_dir="${DSX_GUEST_STATE_DIR:-/var/lib/dsx-guest}"
readonly network_helper="${DSX_GUEST_NETWORK_HELPER:-/usr/local/libexec/configure-dsx-guest-network}"

[ -f "$environment" ] || exit 0
# shellcheck source=/dev/null
. "$environment"

case ${1:-} in
host-key)
  [ -n "${DSX_GUEST_HOST_KEY:-}" ] || exit 0
  umask 077
  pending=$(mktemp "$ssh_dir/.dsx-guest-host-key.XXXXXX")
  trap 'rm -f "$pending" "$pending.pub"' EXIT
  printf '%s' "$DSX_GUEST_HOST_KEY" | base64 -d >"$pending" 2>/dev/null || {
    echo "DSX_GUEST_HOST_KEY is not base64" >&2
    exit 1
  }
  ssh-keygen -y -f "$pending" >"$pending.pub" 2>/dev/null || {
    echo "DSX_GUEST_HOST_KEY is not an SSH private key" >&2
    exit 1
  }
  case $(cat "$pending.pub") in
    ssh-ed25519\ *) ;;
    *) echo "DSX_GUEST_HOST_KEY is not an Ed25519 key" >&2; exit 1 ;;
  esac
  for type in rsa dsa ecdsa; do
    rm -f "$ssh_dir/ssh_host_${type}_key" "$ssh_dir/ssh_host_${type}_key.pub"
  done
  if cmp -s "$pending" "$ssh_dir/ssh_host_ed25519_key" && cmp -s "$pending.pub" "$ssh_dir/ssh_host_ed25519_key.pub"; then
    exit 0
  fi
  chmod 0644 "$pending.pub"
  mv -f "$pending.pub" "$ssh_dir/ssh_host_ed25519_key.pub"
  chmod 0600 "$pending"
  mv -f "$pending" "$ssh_dir/ssh_host_ed25519_key"
  trap - EXIT
  echo "installed the guest's own SSH host key"
  ;;
network)
  [ -n "${DSX_GUEST_NETWORK:-}" ] || exit 0
  # Once for each machine: later changes (the DHCP hand-off, for example) are not undone at the next boot.
  applied="$state_dir/network"
  if [ -f "$applied" ] && [ "$(cat "$applied")" = "$DSX_GUEST_NETWORK" ]; then
    exit 0
  fi
  set -f
  # shellcheck disable=SC2086 # the value is a list of arguments
  set -- $DSX_GUEST_NETWORK
  set +f
  [ "$#" -ge 3 ] && [ "$#" -le 6 ] || {
    echo "DSX_GUEST_NETWORK must have 3 to 6 arguments" >&2
    exit 1
  }
  count=$#
  for argument in "$@"; do
    [ "$argument" = - ] && argument=
    set -- "$@" "$argument"
  done
  shift "$count"
  sh "$network_helper" "$@"
  install -d -m 0755 "$state_dir"
  printf '%s\n' "$DSX_GUEST_NETWORK" >"$applied.pending"
  mv -f "$applied.pending" "$applied"
  echo "applied the guest's static site address"
  ;;
*)
  echo "usage: dsx-guest-boot.sh host-key|network" >&2
  exit 2
  ;;
esac
