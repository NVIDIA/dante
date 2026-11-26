# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

FROM ubuntu:24.04

WORKDIR /build

RUN apt update && \
    apt install -y \
        python3 \
        python3-pip \
        git \
        curl \
        jq \
        docker-buildx

RUN pip3 install --break-system-packages rust-just

## Install the docker-cli
## No need to use the docker daemon - dind provides that via socket!
ENV DOCKERVERSION=24.0.5
RUN curl -fsSLO https://download.docker.com/linux/static/stable/x86_64/docker-${DOCKERVERSION}.tgz \
  && tar xzvf docker-${DOCKERVERSION}.tgz --strip 1 \
                 -C /usr/local/bin docker/docker \
  && rm docker-${DOCKERVERSION}.tgz
