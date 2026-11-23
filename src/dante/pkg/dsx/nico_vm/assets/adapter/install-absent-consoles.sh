#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
# Runs inside the installed BFB OS, before its first boot.
#
# The BFB enables a login prompt on two BlueField consoles the virtual DPU
# does not have. systemd waits its default 90 seconds for each device on
# every boot, which holds back multi-user.target and the units after it,
# including the one that reports the installation as finished. Mask the two
# prompts; the console the virtual DPU does have, ttyAMA0, keeps its own.
set -euo pipefail

main() {
    install -d -m 0755 /etc/systemd/system
    for console in hvc0 ttyAMA1; do
        ln -sfn /dev/null "/etc/systemd/system/serial-getty@${console}.service"
    done
}

main </dev/null
