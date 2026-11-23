#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail

# Every new DPU disk pulls the public DPF service images again, one at a
# time. Point containerd at the pull-through caches activate.sh starts on the
# deployment host. containerd falls back to the registry itself when a cache
# does not answer. Keep this list identical to the one in activate.sh.
main() {
    local mirror registry port
    for mirror in ghcr.io=5101 nvcr.io=5102 quay.io=5103 registry.k8s.io=5104; do
        registry=${mirror%=*}
        port=${mirror#*=}
        install -d -m 0755 "/etc/containerd/certs.d/$registry"
        printf 'server = "https://%s"\n\n[host."http://192.168.50.250:%s"]\n  capabilities = ["pull", "resolve"]\n' \
            "$registry" "$port" >"/etc/containerd/certs.d/$registry/hosts.toml"
    done
}

main </dev/null
