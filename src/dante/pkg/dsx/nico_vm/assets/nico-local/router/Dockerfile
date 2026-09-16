# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

FROM debian:trixie-slim
# iptables: the lab router NATs tenant VRF traffic out its pod interface so
# tenants get internet egress (see k8s/router.yaml start.sh).
RUN apt-get update && apt-get install -y --no-install-recommends frr iproute2 iptables procps ca-certificates \
    && rm -rf /var/lib/apt/lists/*
