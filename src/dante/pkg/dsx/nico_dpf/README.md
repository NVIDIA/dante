<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# NICo DPF assets

This package bundles the `nico-local-dpf` VM definitions, hardware image recipes,
and host scripts, along with archive and path helpers. The lifecycle tasks own
DPF execution in their `dpf.go` files and run their embedded `scripts/dpf.sh`
through the existing SSH client.

The example assets live under `assets/reference`, with host configuration and
build scripts under `assets/adapter`. The asset manifest validates file SHA-256
values before archiving. Generated disks, firmware, build outputs, and caches
are excluded. DANTE builds NICo service images through `build-nico-images`.
Go build inputs use `.txt` suffixes in the package and regain their original
names when archived.

Preparation configures a 13-VM topology on the existing MicroK8s host: a ToR
and three groups of host, DPU, host BMC, and DPU BMC.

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
All DPF task flags default to disabled. A current explicit vmctl runtime override
is required; DANTE's older bundled runtime lacks the required DPF media operations.
