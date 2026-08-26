<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Embedded NICo VM source inputs

These source-only assets were derived from the `examples/nico-local` and
`examples/nico-e2e/images/{dpu-agent,dhcp-server}` trees in the sibling `vm`
development repository on 2026-08-21. Generated qcow images, Packer manifests,
caches, runtime state, and example prose are intentionally excluded.

The SHA-256 of the sorted `sha256sum` manifest for the included upstream files
was `a888a9fbac21ed18547f89213c71e2889fd2c360e2adec14f0017bc980a70ca7`.
DANTE then adapted the orchestration scripts for streamed sudo credentials,
mandatory forced reconciliation, MicroK8s-owned Multus readiness, exact NICo
state snapshot and restoration, best-effort partial-state cleanup, and building the
embedded TFTP helper without depending on the sibling `vm` Go module. Default
source-derived binaries and registry images are rebuilt instead of trusting
fixed-name outputs left by an earlier deploy.

The manifest digest above identifies the exact imported source snapshot before
the DANTE adaptations. The adapted copies in this directory are DANTE source
files licensed under Apache-2.0, as declared by their SPDX headers and the
repository's root `LICENSE` file.

The production source for `vm`, `nico-hardware-shim`, and `nico-flint` now
lives under DANTE's top-level `src/` tree. `Dockerfile.dante` cross-compiles
those tools into `/dante/src/nico-vm-tools`; the lifecycle client streams the
`vm` executable matching the controller/managed-host architecture and the
arm64 DPU simulation artifacts to the managed host and records their content
digests. No vm or hardware-shim source checkout is required on the target
host.
