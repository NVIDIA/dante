<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Vendored vm source

This production-only source snapshot was imported from NVIDIA's `vmctl`
development source on 2026-08-21. DANTE rehomes its Go module path under
`github.com/nvidia/dante/src/vm`, builds `cmd/vm` for Linux/amd64 and
Linux/arm64, and stores the matching controller payloads under
`/dante/src/nico-vm-tools` in the runtime container.

The import includes the Go module, production Go packages, and embedded state
migrations. Tests, examples, documentation, Git metadata, generated binaries,
VM images, caches, and runtime state are intentionally excluded. DANTE added
its Apache-2.0 SPDX header to the imported source files.

Before this provenance file and the DANTE module-path adaptation were added,
the SHA-256 of the sorted `sha256sum` manifest for the vendored tree was
`0e655635f340246874a46b787e99a4d908f295506e5d8f83d937f1689479ce70`.
