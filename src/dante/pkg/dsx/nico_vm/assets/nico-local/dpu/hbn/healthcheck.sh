#!/bin/sh
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -eu
. /etc/vm/environment
if [ "${NICO_HARDWARE_SHIM_HOST_COMMANDS:-false}" = true ]; then
  # Query the same real VM OVS used by the shim's host-command executor.
  # openvswitch-common in the HBN image does not contain ovs-vsctl.
  nsenter --mount=/proc/1/ns/mnt --net=/proc/1/ns/net \
    --root=/proc/1/root --wdns=/ -- ovs-vsctl --timeout=2 show >/dev/null
else
  ovs-vsctl --timeout=2 show >/dev/null
fi
# Supply credentials on stdin, never in the probe's process arguments.
authorization=$(printf '%s:%s' "$NVUE_USERNAME" "$NVUE_PASSWORD" | base64 -w0)
printf 'header = "Authorization: Basic %s"\n' "$authorization" |
  curl --config - --fail --silent --show-error --noproxy '*' \
    --connect-timeout 1 --max-time 2 --cacert /etc/nico-hardware-shim/tls.crt \
    --resolve nico-hardware-shim:8765:127.0.0.1 \
    --output /dev/null https://nico-hardware-shim:8765/nvue_v1/system
