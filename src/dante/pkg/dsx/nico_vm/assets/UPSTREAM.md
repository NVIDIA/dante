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

On 2026-09-04 the BMC path was aligned with the current `vm` implementation.
`bmc-mock/configurable-dpu-firmware.patch` is the current vmctl downstream
patch (SHA-256
`1c7bdc9bcc96640c12c9c82b201e2e2318770cebe47e31332b948c880203b2e6`).
The builder copies the configured infra-controller checkout into an isolated
temporary directory and applies that patch with fuzz disabled, leaving the
operator's source checkout unchanged. The patch makes generated DPU firmware
inventory configurable and synchronizes persistent Redfish boot order with
the bounded libvirt backend. The BMC guest runs that backend through the
vendored `vm-bmc-virsh` adapter and the native VM daemon's vsock protocol.
The retired `nico-redfish-overlay` is intentionally absent.

On 2026-09-08 the embedded Packer recipes were aligned with vmctl's current
recipe metadata contract. Runtime image metadata now uses reserved top-level
`local.vm_*` values, and the retired manifest post-processor and
`packer-manifest.json` cache dependency are intentionally absent.

The production source for `vm`, `vm-bmc-virsh`, `nico-hardware-shim`, and `nico-flint` now
lives under DANTE's top-level `src/` tree. `Dockerfile.dante` cross-compiles
those tools into `/dante/src/nico-vm-tools`; the lifecycle client streams the
`vm` executable matching the controller/managed-host architecture, the amd64
BMC adapter, and the arm64 DPU simulation artifacts to the managed host and
records their content digests. No vm or hardware-shim source checkout is
required on the target host.
