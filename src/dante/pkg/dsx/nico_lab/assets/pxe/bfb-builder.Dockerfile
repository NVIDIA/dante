# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
ARG BASE_IMAGE
FROM ${BASE_IMAGE}

# The upstream BFB task invokes its own official cross-compiler container,
# downloads firmware/packages, and repacks the initramfs without booting a VM.
RUN apt-get update && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
    docker.io file pigz wget && rm -rf /var/lib/apt/lists/*
