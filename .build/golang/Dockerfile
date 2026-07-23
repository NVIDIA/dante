# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

FROM ubuntu:24.04

WORKDIR /build

RUN apt update && \
    apt install -y \
        git \
        curl \
        python3 \
        python3-pip \
        jq \
        git-lfs 

RUN pip3 install --break-system-packages rust-just

COPY Justfile .
COPY ./.build/Justfiles .build/Justfiles/

RUN mkdir -p /root/.local
RUN just install-go 
ENV PATH /root/.local/go/bin:$PATH
RUN go version

RUN just install-staticcheck
ENV PATH /root/go/bin:$PATH
RUN staticcheck -help 
