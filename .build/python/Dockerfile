# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

FROM python:3.13-bookworm

RUN apt update && \
    apt install -y \
        git \
        curl \
        jq && \
    rm -rf /var/lib/apt/lists/*

RUN pip3 install rust-just
