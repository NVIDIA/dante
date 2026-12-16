# syntax=docker/dockerfile:1.7
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
ARG NVOS_BUILDER_IMAGE=rust:1.97.1-slim-bookworm@sha256:96c0af8cf054fd006435089f0076729716784ec9be485bd655de59c55df105ce
FROM golang:1.25.12@sha256:dbeddb5e728ea4b5ba7920574413e311025ffa42d196793857e4d160e8dfe60d AS control
WORKDIR /control
COPY control/*.go ./
RUN CGO_ENABLED=0 GO111MODULE=off go build -trimpath -o /devlab-nv-control .

FROM ${NVOS_BUILDER_IMAGE} AS builder
RUN apt-get update && apt-get install -y --no-install-recommends \
    clang gcc git libc6-dev libprotobuf-dev mold pkg-config protobuf-compiler && \
    rm -rf /var/lib/apt/lists/*
ENV CARGO_HOME=/cargo-home CARGO_TARGET_DIR=/cargo-target CARGO_BUILD_JOBS=3
WORKDIR /source
COPY source/ .
COPY --chmod=0755 source/dev/linkers/clang-mold /usr/local/bin/clang-mold
COPY devlab-nvos.rs crates/bmc-mock/src/bin/devlab-nvos.rs
COPY infra-controller.patch /tmp/infra-controller.patch
# Reuse the public NVUE and NMX-C routers. The adapter binds the rack's
# selected management identity and keeps the fault injection routes private.
RUN git apply /tmp/infra-controller.patch
RUN --mount=type=cache,id=nico-bmc-mock-cross-cargo-home,target=/cargo-home,sharing=locked \
    --mount=type=cache,id=nico-bmc-mock-cross-cargo-target,target=/cargo-target,sharing=locked \
    CARGO_TARGET_AARCH64_UNKNOWN_LINUX_GNU_LINKER=/usr/local/bin/clang-mold \
    cargo build --locked --release --target aarch64-unknown-linux-gnu -p bmc-mock --bin devlab-nvos && \
    install -D /cargo-target/aarch64-unknown-linux-gnu/release/devlab-nvos /out/usr/local/bin/devlab-nvos && \
    install -D -m 0644 /dev/null /out/usr/share/devlab/public-nvos

FROM scratch
COPY --from=builder /out/ /
COPY --from=control /devlab-nv-control /usr/local/libexec/devlab-nv-control
