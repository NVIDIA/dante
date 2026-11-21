#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
# Runs inside the installed BFB OS, before its first boot.
#
# The kubelet pulls one image at a time. A newly installed DPU has about
# twenty to pull, and the network and HBN images wait behind the telemetry
# ones for minutes. Let the kubelet pull them all at once, without its limit
# on pulls per second; they come from the host's caches. The platform's
# kubelet start step writes the kubelet's extra arguments on every start, so
# these are added after it each time.
set -euo pipefail

main() {
    install -d -m 0755 /usr/local/libexec /etc/systemd/system/kubelet.service.d
    cat > /usr/local/libexec/dante-parallel-image-pulls <<'SCRIPT'
#!/bin/bash
set -euo pipefail
defaults=${1:-/etc/default/kubelet}
grep -q '^KUBELET_EXTRA_ARGS=' "$defaults"
sed -i -E '/^KUBELET_EXTRA_ARGS=/ { /--serialize-image-pulls/! s/$/ --serialize-image-pulls=false --registry-qps=0/ }' "$defaults"
SCRIPT
    chmod 0755 /usr/local/libexec/dante-parallel-image-pulls
    # Sorted after the platform's own kubelet drop-in, whose start step
    # writes the arguments. A failure leaves the kubelet's defaults.
    printf '[Service]\nExecStartPre=-/usr/local/libexec/dante-parallel-image-pulls\n' \
        > /etc/systemd/system/kubelet.service.d/30-dante-parallel-image-pulls.conf
}

main </dev/null
