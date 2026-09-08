<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Vendored vm source

This production-only source snapshot was imported from NVIDIA's `vmctl`
`main` branch at commit `939ab3edae2dd8c860857c569c3ee7bdbfe738bb` on
2026-09-08. DANTE rehomes its Go module path under
`github.com/nvidia/dante/src/vm`, builds `cmd/vm` for Linux/amd64 and
Linux/arm64, and stores the matching controller payloads under
`/dante/src/nico-vm-tools` in the runtime container.

The import includes the Go module, production Go packages, embedded state
migrations, and the bounded `library/bmc/shims/virsh` adapter used by NICo's
`bmc-mock`. Tests, testdata, examples outside that production shim,
documentation, Git metadata, generated binaries, VM images, caches, and
runtime state are intentionally excluded. DANTE retains the imported
Apache-2.0 SPDX headers.

Before this provenance file and the DANTE module-path adaptation were added,
the SHA-256 of the sorted `sha256sum` manifest for the vendored tree was
`152f37c6e54ac2437e0b0493fa76ee9bdb1b7fa22077bfa5fab1bf9186faf935`.
