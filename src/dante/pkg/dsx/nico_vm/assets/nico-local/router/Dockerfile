# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

FROM debian:trixie-slim
RUN apt-get update && apt-get install -y --no-install-recommends frr iproute2 procps ca-certificates \
    && rm -rf /var/lib/apt/lists/*
