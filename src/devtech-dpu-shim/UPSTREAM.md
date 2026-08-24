<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Vendored devtech-dpu-shim source

This production-only source snapshot was imported from NVIDIA's
`devtech-dpu-shim` source at commit
`feb63bcd18c86f7f214bb44b5d52c55168336716` on 2026-08-21. DANTE rehomes its
Go module path under `github.com/nvidia/dante/src/devtech-dpu-shim`, builds
`nico-hardware-shim` and `nico-flint` for Linux/arm64, and stores the resulting
controller payloads under `/dante/src/nico-vm-tools` in the runtime container.

The import includes the Go module, production Go packages, and the hardware
shim systemd unit. Tests, documentation, Git metadata, and generated binaries
are intentionally excluded. DANTE added its Apache-2.0 SPDX header to the
imported source files.

Before this provenance file and the DANTE module-path adaptation were added,
the SHA-256 of the sorted `sha256sum` manifest for the vendored tree was
`ecd819151aacc591d195bda9ea07ac31bdb98b028108260b3a4edf2bf72b4b69`.
