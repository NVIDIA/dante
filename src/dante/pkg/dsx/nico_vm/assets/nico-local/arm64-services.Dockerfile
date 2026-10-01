# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

FROM debian:bookworm-slim AS runtime
# build-arm64-nico exports the compiler libraries into this explicit context,
# so a Docker-container Buildx builder does not need the daemon-local image.
COPY target-arm64-local/cross-libs/libudev.so.1 target-arm64-local/cross-libs/libudev.so.1.7.5 /lib/aarch64-linux-gnu/

FROM runtime AS dpu-agent
COPY target-arm64-local/aarch64-unknown-linux-gnu/release/forge-dpu-agent /opt/carbide/forge-dpu-agent
ENTRYPOINT ["/opt/carbide/forge-dpu-agent"]

FROM runtime AS dhcp-server
COPY target-arm64-local/aarch64-unknown-linux-gnu/release/forge-dhcp-server /opt/carbide/forge-dhcp-server
ENTRYPOINT ["/opt/carbide/forge-dhcp-server"]
