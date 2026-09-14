# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

FROM --platform=$BUILDPLATFORM golang:1.26.7-bookworm AS flint-builder
WORKDIR /build
COPY flint.go .
RUN CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -buildvcs=false -trimpath -o /flint flint.go

FROM debian:bookworm-slim AS runtime
# The client exports these exact libraries from the reference cross-compiler
# image, making them available to DANTE's isolated Buildx builder.
COPY cross-libs/libudev.so.1 /lib/aarch64-linux-gnu/libudev.so.1
COPY cross-libs/libudev.so.1.7.5 /lib/aarch64-linux-gnu/libudev.so.1.7.5

FROM runtime AS dpu-agent
COPY target-arm64-local/aarch64-unknown-linux-gnu/release/forge-dpu-agent /opt/carbide/forge-dpu-agent
COPY --from=flint-builder /flint /usr/local/bin/flint
ENTRYPOINT ["/opt/carbide/forge-dpu-agent"]

FROM runtime AS dhcp-server
COPY target-arm64-local/aarch64-unknown-linux-gnu/release/forge-dhcp-server /opt/carbide/forge-dhcp-server
ENTRYPOINT ["/opt/carbide/forge-dhcp-server"]
