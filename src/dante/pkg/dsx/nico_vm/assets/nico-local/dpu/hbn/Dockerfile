# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
FROM ubuntu:24.04@sha256:008173c23f95b170204355c12626cb5a965d779a7e1283b09e9cffbb1bf33ca3
RUN apt-get update && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
    ca-certificates curl iproute2 openvswitch-common util-linux \
    && rm -rf /var/lib/apt/lists/*
COPY nico-hardware-shim /usr/local/bin/nico-hardware-shim
COPY entrypoint.sh healthcheck.sh /usr/local/bin/
ENTRYPOINT ["/usr/local/bin/entrypoint.sh"]
LABEL org.opencontainers.image.title="NICo simulator HBN boundary" \
      org.opencontainers.image.description="Runs the real networking shim against the VM's OVS dataplane"
