<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# NICo DPF assets

This package bundles the DPF VM definitions, hardware image recipes,
and host scripts, along with archive and path helpers. The lifecycle tasks own
DPF execution in their `dpf.go` files and run their embedded `scripts/dpf.sh`
through the existing SSH client.

The build assets live under `assets/reference`, with host configuration and
build scripts under `assets/adapter`. The asset manifest validates file SHA-256
values before archiving. Generated disks, firmware, build outputs, and caches
are excluded. DANTE builds NICo service images through `build-nico-images`.
Go build inputs use `.txt` suffixes in the package and regain their original
names when archived.

Component READMEs under `assets/reference` describe those components in the
original vmctl source tree, including its paths, standalone topology, and
historical test records. Follow the DANTE task sequence below for this package's
deployment on existing MicroK8s.

Preparation configures a 13-VM topology on the existing MicroK8s host: a ToR
and three groups of host, DPU, host BMC, and DPU BMC. The stack uses virtio
NICs and software RDMA, with no native mlx5 device attachments.
Preparation installs the matching QEMU frontend and uses official MFT
packages, configurable through `dpf.mft_arm64_package_path` (and
`dpf.mft_host_package_path` on x86). When left unset, DANTE downloads the
pinned MFT build from NVIDIA's public CUDA apt repository and caches it under
the DPF artifact directory on the remote host.

Use `prepare-nico-dpf` before deploying DPF prerequisites and Core,
`deploy-nico-vms` with `dpf.enabled: true` for VM and DPF lab setup, then
`exercise-nico-machine-flow` with `dpf.enabled: true` and `register_only: false`
for Expected Machine enrollment and readiness verification. Remove DPF
prerequisites before DPF VM cleanup.

The task scripts are in each task's `scripts/dpf.sh`: preparation validates and
stages inputs, VM deployment activates the lab and finishes setup, machine flow
observes provisioning after Expected Machine enrollment, and VM destruction
uses current cleanup scripts with the saved ownership records. SSH provides
streamed task logs and dry-run recording for those operations.
The workflow example is `docs/examples/dsx/dante-nico-dpf.yaml` at repository root.
All DPF task flags default to enabled.

Final verification requires fresh external FMDS activity from every DPU agent.
The adapter observes `carbide_dpu_agent_report_total` with
`outcome="ok",report_loop="fmds_push"` twice or more, requiring an increase
within 90 seconds. NICo emits this counter only from its external FMDS update
path; embedded FMDS does not emit it. This proves current external connection
activity, not delivery of a particular metadata payload. Missing, malformed,
duplicate, unchanged, or reset counters fail verification. Historical error
samples do not invalidate a fresh successful update. The imported verifier's
older `fmds_external_connected` gauge is absent from the supported NICo source,
so the adapter replaces that check only in the runtime copy. The reference
snapshot and its manifest remain unchanged.

The reference snapshot comes from published vmctl main at
`9ebda356ed6c28c3457c164f73e625460ed5715e`, matching the vendored VM runtime.
The DPF example uses stack format 0.1 with separate OOB, uplink, host-link,
and secondary-uplink virtio NICs. Its first-boot template, renderer, hardware
model, and verification scripts are imported together. Runtime source provenance
and downstream adaptations are documented in `src/vm/UPSTREAM.md`.

For this topology, the adapter builds the DPU base with Ubuntu Noble's HWE
kernel instead of the generic library's vendor OFED driver. It verifies that
the selected boot kernel supplies in-tree RDMA and firmware-control modules;
the DPU child image still requires `rdma_rxe` and `fwctl` to load and
`/sys/class/fwctl` to exist. Mixing stock RXE with a vendor RDMA core can fail
these checks because their kernel symbol versions differ. The adapter rejects
other stack versions, native device attachments, and non-virtio NIC models
before applying this image adaptation. The imported reference stays intact.

The adapted provisioner is materialized inside the base image's build directory
and consumed by its Packer recipe, so VM image caching includes the provisioner
bytes. Changes invalidate that base and its dependent DPU/BFB layers without
discarding unrelated images. Rebuild DPU/BFB artifacts and recreate the DPF
workspace to adopt kernel or topology changes. Updating sources does not
migrate existing deployed VMs.

The DPU image includes simulated `mlxconfig`, `mlxdevm`, `mlxfwreset`,
`mlnx-sf`, and `mlxprivhost` commands for the vmctl hardware model.
Rebuild the DPU image and redeploy to restore these commands on existing VMs.
