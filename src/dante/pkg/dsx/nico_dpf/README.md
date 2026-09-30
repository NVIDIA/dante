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
and three groups of host, DPU, host BMC, and DPU BMC. Each group shares one
native mlx5 logical device with host, DPU-client, and DPU-server attachments.
Preparation installs the matching native QEMU frontend and uses official MFT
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

The reference snapshot comes from published vmctl main at
`9ebda356ed6c28c3457c164f73e625460ed5715e`, matching the vendored VM runtime.
The DPF example uses stack format 0.1 with separate OOB, uplink, host-link,
and secondary-uplink virtio NICs. Its first-boot template, renderer, hardware
model, and verification scripts are imported together. Runtime source provenance
and downstream adaptations are documented in `src/vm/UPSTREAM.md`.

Rebuild DPU/BFB artifacts and recreate the DPF workspace to adopt the changed
network topology. Existing deployed VMs are not migrated by updating sources.

The DPU image includes simulated `mlxconfig`, `mlxdevm`, `mlxfwreset`,
`mlnx-sf`, and `mlxprivhost` commands for the vmctl hardware model.
Rebuild the DPU image and redeploy to restore these commands on existing VMs.
