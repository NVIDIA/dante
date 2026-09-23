# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

FROM ubuntu:24.04@sha256:008173c23f95b170204355c12626cb5a965d779a7e1283b09e9cffbb1bf33ca3
# Standard Ubuntu noble/universe package, not a simulated proxy protocol.
RUN apt-get update && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends microsocks=1.0.3-2 \
    && dpkg-query -W -f='${Package} ${Version}\n' microsocks libc6 > /usr/share/nico-socks-packages.txt \
    && rm -rf /var/lib/apt/lists/*
USER 65534:65534
ENTRYPOINT ["/usr/bin/microsocks"]
LABEL org.opencontainers.image.title="NICo local site SOCKS proxy" \
      org.opencontainers.image.description="Ubuntu microsocks 1.0.3-2 for native DPU extension image pulls"
