#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
# Runs inside the installed BFB OS, before its first boot.
#
# The DPF agent powers the DPU off after the first boot and does not exit on
# SIGTERM, so systemd waits its default 90 seconds before the DPU powers off.
# NICo turns the host back on after its power-down wait; a DPU that is still
# shutting down then misses that power-on and stays off. Stop the agent after
# five seconds instead. The drop-in is in place before cloud-init installs the
# agent package, so systemd reads it when it first loads the unit.
set -euo pipefail

main() {
    install -d -m 0755 /etc/systemd/system/dpu-agent.service.d
    printf '[Service]\nTimeoutStopSec=5s\n' >/etc/systemd/system/dpu-agent.service.d/10-dante-stop-timeout.conf
}

main </dev/null
