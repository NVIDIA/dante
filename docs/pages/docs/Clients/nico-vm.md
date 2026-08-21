<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# NICo VM Client

## Overview

The `nico_vm` package is the internal, dry-run-aware client used by the four
NICo managed-host VM tasks. Task code delegates host mutation to this client;
the client sends bounded scripts and source archives through DANTE's SSH
client. No task invokes a third-party CLI directly.

The client owns four operations:

| Operation | Behavior |
| --- | --- |
| `Install` | Installs x86 and ARM VM/PXE build dependencies, stages or builds a workspace-local `vm` executable, applies exact-path host policy, and runs `vm doctor`. |
| `Deploy` | Stages content-addressed source assets, cross-builds the ARM64 DPU boundary, requires `vm stack build`, starts 12 VMs, exports networks, installs Multus as needed, attaches NICo, and verifies readiness. |
| `Destroy` | Restores captured NICo resources, withdraws networks, removes DANTE-installed Multus, and destroys the VM stack while continuing after individual cleanup failures. |
| `Uninstall` | Removes the exact apt package set, DANTE-owned host policy, HashiCorp apt configuration, and validated working directory. |

## Embedded assets

Only source inputs are embedded: shell orchestration, Packer HCL, Kubernetes
manifests, provisioning files, Dockerfiles, and the small local TFTP helper's
Go source. Generated qcow images, Packer manifests, caches, VM runtime state,
and the `vm` executable are excluded. The `devtech-dpu-shim` checkout remains
an explicit deploy input; DANTE builds its hardware shim, bootstrap, modeled
`flint`, discovery, overlay, and controller binaries in place.

At runtime the client creates a gzip tar archive, computes its SHA-256 digest,
and stages it under `<working_directory>/assets/<digest>`. A completion marker
makes repeated staging idempotent, while incomplete content is replaced.

## Dry-run behavior

Every operation flows through the SSH client in dry-run mode. Scripts and
archives are represented by byte counts and SHA-256 digests in the action log;
binary or secret content is not recorded. A nil SSH client is valid only in
dry-run mode.

## Safety boundaries

Working directories must be absolute, narrow remote paths with at least three
components. This protects the recursive uninstall and content-addressed asset
replacement operations from broad targets. The `vm` executable is always
scoped to `<working_directory>/bin/vm`.
