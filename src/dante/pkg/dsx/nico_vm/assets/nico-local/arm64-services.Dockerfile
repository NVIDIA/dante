# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

FROM debian:bookworm-slim AS runtime
ARG NICO_TARGET_DIR=target-arm64-local
ARG NICO_RUST_TARGET=aarch64-unknown-linux-gnu
ARG NICO_LIBDIR=aarch64-linux-gnu
# build-arm64-nico exports the compiler libraries into this explicit context,
# so a Docker-container Buildx builder does not need the daemon-local image.
COPY ${NICO_TARGET_DIR}/cross-libs/libudev.so.1 ${NICO_TARGET_DIR}/cross-libs/libudev.so.1.7.5 /lib/${NICO_LIBDIR}/

FROM runtime AS dpu-agent
COPY ${NICO_TARGET_DIR}/${NICO_RUST_TARGET}/release/forge-dpu-agent /opt/carbide/forge-dpu-agent
ENTRYPOINT ["/opt/carbide/forge-dpu-agent"]

FROM runtime AS dhcp-server
COPY ${NICO_TARGET_DIR}/${NICO_RUST_TARGET}/release/forge-dhcp-server /opt/carbide/forge-dhcp-server
ENTRYPOINT ["/opt/carbide/forge-dhcp-server"]
