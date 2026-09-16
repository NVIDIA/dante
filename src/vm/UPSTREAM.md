<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Vendored vm source

This production-only source snapshot was refreshed from NVIDIA's `vmctl`
`vmctl-1` working tree on 2026-09-14. The exact source contents are identified
by the SHA-256 below; this working-tree refresh does not assert a Git revision.
It replaces the 2026-09-08 snapshot of commit
`939ab3edae2dd8c860857c569c3ee7bdbfe738bb`.

DANTE rehomes the Go module path under `github.com/nvidia/dante/src/vm`,
builds `cmd/vm` for Linux/amd64 and Linux/arm64, and stores the matching
controller payloads under `/dante/src/nico-vm-tools` in the runtime container.

The refresh includes the versioned BMC `boot_selection` and `set_boot_media`
operations required by the DPF installer, the matching `vm-bmc-virsh` adapter,
and state migration 35 for reserving and consuming one-time media boots.
Existing schema-34 state is upgraded by the VM runtime when opened.

The import includes `go.mod`, `go.sum`, production Go packages under `cmd/`
and `internal/`, embedded state migrations, and the bounded
`library/bmc/shims/virsh` adapter used by NICo's `bmc-mock`. Tests, testdata,
examples outside that production shim, other documentation, Git metadata,
generated binaries, VM images, caches, and runtime state are excluded.
DANTE retains the imported Apache-2.0 SPDX headers.

Before this provenance file and the DANTE module-path adaptation were added,
the SHA-256 of the sorted manifest of the 340 imported files was
`b8298362644a0aaaaefbfd024e4ca27b944e0ff2e07e951a3e9eed22bd74e0b1`. Each manifest line contains the file's SHA-256, two spaces, its
source-relative POSIX path, and a newline; lines are sorted by path.
