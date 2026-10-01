#!/bin/sh
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -eu

# These kernel objects do not survive a DPU reboot. Restore them before the
# native agent queries its metadata subfunction and applies NVUE configuration.
ip link set dev host0 up
ip link set dev fabric0 up
if ! ip link show dev pf0hpf >/dev/null 2>&1; then
  ip link property add dev host0 altname pf0hpf
fi
if ! ip link show dev pf0dpu1 >/dev/null 2>&1; then
  ip link add pf0dpu1 type veth peer name pf0dpu1_if
fi
ip link set dev pf0dpu1_if alias nico-hardware-shim
ip link set dev pf0dpu1 up
ip link set dev pf0dpu1_if up
