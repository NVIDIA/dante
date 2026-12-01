# syntax=docker/dockerfile:1.7
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
ARG NVOS_BUILDER_IMAGE
FROM ${NVOS_BUILDER_IMAGE} AS builder
RUN apt-get update && apt-get install -y --no-install-recommends \
    clang cmake gcc git libc6-dev libssl-dev make mold pkg-config protobuf-compiler && \
    rm -rf /var/lib/apt/lists/*
ENV CARGO_HOME=/cargo-home CARGO_TARGET_DIR=/cargo-target
WORKDIR /source
COPY source/ .
COPY mirage-nvos.rs crates/nvos/src/bin/mirage-nvos.rs
COPY nmxc-hello.patch /tmp/nmxc-hello.patch
RUN git apply /tmp/nmxc-hello.patch
# The launcher uses only dependencies already in the pinned NVOS crate.
# Keep the pin's Bazel sonic-rs patch when using Cargo for this library-only
# release build. Cargo's stable release build needs no dev Cranelift setting.
# The newer compiler also detects a redundant qualifier in the build script.
RUN --mount=type=cache,target=/cargo-home/registry,sharing=locked \
    --mount=type=cache,target=/cargo-home/git,sharing=locked \
    --mount=type=cache,target=/cargo-target,sharing=locked \
    export RUSTUP_TOOLCHAIN=1.100.0 && \
    sed -i '/^codegen-backend *=/d' .cargo/config.toml && \
    sed -i 's/let mut stdout = std::io::stdout();/let mut stdout = io::stdout();/' crates/nvos/build.rs && \
    cargo info sonic-rs@0.5.10 >/dev/null && \
    patch=/source/bazel/patches/sonic-rs-0.5.10-preservation-options.patch && \
    set -- /cargo-home/registry/src/*/sonic-rs-0.5.10 && test "$#" -eq 1 && \
    (cd "$1" && if git apply --check "$patch" 2>/dev/null; then git apply "$patch"; else git apply --reverse --check "$patch"; fi) && \
    cargo clean --release -p sonic-rs && \
    cargo build --locked --release -p nvos --bin mirage-nvos && \
    install -D /cargo-target/release/mirage-nvos /out/usr/local/bin/mirage-nvos

FROM scratch
COPY --from=builder /out/ /
