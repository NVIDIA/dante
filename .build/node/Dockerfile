# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

FROM node:22-bookworm-slim 

RUN apt update && \
    apt install -y \
        git \
        curl \
        python3 \
        python3-pip \
        jq 

RUN npm install eslint -g
RUN pip3 install --break-system-packages rust-just
