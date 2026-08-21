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
was `68b20ffe6b310ec4a6ef9402562545591d0a5dcbfdeca6c0cc03e6ebe04459ff`.
DANTE then adapted the orchestration scripts for streamed sudo credentials,
mandatory forced reconciliation, DANTE-owned Multus markers, exact NICo state
snapshot and restoration, best-effort partial-state cleanup, and building the
embedded TFTP helper without depending on the sibling `vm` Go module.

The manifest digest above identifies the exact imported source snapshot before
the DANTE adaptations. The adapted copies in this directory are DANTE source
files licensed under Apache-2.0, as declared by their SPDX headers and the
repository's root `LICENSE` file.

The `vm` executable is not embedded or distributed by DANTE.
`install-nico-vm-prereqs` requires an explicitly configured binary or source
checkout and records the staged executable's version and SHA-256 digest.
