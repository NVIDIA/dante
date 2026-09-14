<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# NICo VM Client

## Overview

The `nico_vm` package is the internal, dry-run-aware client used for NICo VM
runtime installation, uninstallation, and the non-DPF VM lifecycle.
Task code delegates those host operations to this client;
the client sends bounded scripts and source archives through DANTE's SSH
client. No task invokes a third-party CLI directly.

DPF-enabled [deployment](../Tasks/deploy-nico-vms.md) and
[cleanup](../Tasks/destroy-nico-vms.md) run their task-owned scripts through
the existing SSH client. VM runtime installation and uninstallation remain shared.

The client owns lifecycle operations plus one-shot Machine-flow phases:

| Operation | Behavior |
| --- | --- |
| `Install` | Installs x86 and ARM VM/PXE build dependencies, stages or builds a workspace-local `vm` executable, applies exact-path host policy, enables owned user lingering, installs the per-user daemon, and runs `vm doctor`, including a real rootless user/network namespace policy probe. |
| `Deploy` | Verifies the installed per-user daemon, stages content-addressed source assets and bundled DPU tools, rebuilds source-derived ARM64 and container artifacts, and reuses input-matched VM images or builds missing/stale images. It starts a bootstrap topology, exports `M+2` networks, snapshots and reconciles the test-only NICo site settings, disables Site Explorer Machine creation, attaches NICo, publishes the live `site-root` certificate through NICo PXE, and only then starts the directly injected DPUs and their BMCs from the complete `4M`-VM manifest. |
| `WaitForDPUDiscovery` | Waits only for selected DPU guests to obtain their DHCP-created NICo Machine-interface IDs, returning no certificate material. |
| `Verify` | Checks complete VM, network, Multus, BMC, PXE, and NICo readiness after the task has made any required direct Forge discovery calls, including NICo-issued agent certificates for the first `N` groups. |
| `Destroy` | Checks the installed daemon, restores captured NICo resources, withdraws networks, and destroys every resource owned by the VM stack, including older manifest orphans. Even when daemon or stack cleanup fails, it continues by removing the daemon, restoring DANTE-owned lingering, and performing any requested workspace removal. The workspace and its VM image cache are retained by default. |
| `Uninstall` | Safely removes any remaining per-user daemon and current or legacy DANTE-owned affinity artifacts, restores DANTE-owned lingering, then removes the task-specific apt package set, DANTE-owned host policy, and HashiCorp apt configuration. It removes the validated working directory only when requested. Shared host packages retained by policy are left installed. |
| `RearmDPUs` | Recreates selected blank DPU guests at the PXE boundary without performing discovery sleeps. It supplies every image required by the selected DPU definitions, accepts generated manifests regardless of YAML indentation, and fails if any requested DPU definition is absent. |
| `ObserveDPUAgent` | Performs one immediate DPU service, admin-network, active-root certificate-chain, and agent-produced DHCP configuration observation. |
| `ObserveHostBoot` | Performs one immediate host readiness-marker and Linux boot-ID observation. |

## Embedded assets

Only source inputs are embedded: shell orchestration, Packer HCL, Kubernetes
manifests, provisioning files, Dockerfiles, PXE network configuration, and the
small local TFTP helper's Go source. Generated qcow images, Packer manifests,
caches, and VM runtime state are excluded.

The DANTE container build compiles `vm` for Linux/amd64 and Linux/arm64 from
the vendored top-level `src/vm` module, plus the amd64 `vm-bmc-virsh` adapter
used inside each x86 BMC guest. It also compiles the arm64
`nico-hardware-shim` and `nico-flint` payloads from
`src/devtech-dpu-shim`. Install streams the host-architecture `vm` binary;
deploy streams the BMC adapter and DPU payloads. The managed host therefore
requires neither vm nor hardware-shim source checkout.

At runtime the client creates a gzip tar archive, computes its SHA-256 digest,
and stages it under `<working_directory>/assets/<digest>`. A completion marker
makes repeated staging idempotent, while incomplete content is replaced.
Published VM images remain under `<working_directory>/state`. Deploy records
the embedded asset digest used for stack images and reuses the current images
when that digest and the host architecture still match. Destroy and uninstall
preserve this directory unless `remove_vm_dir` is explicitly enabled.

The runtime is intentionally single-instance per SSH user and host. The
workspace-local executable owns `vm-daemon.service`, including the native BMC
power and one-shot PXE broker. `bmc-mock` uses its libvirt backend with the
strict `power-target` adapter; arbitrary guest-selected libvirt commands or
domains are rejected. Install owns daemon setup; deploy only validates the
running service. VM stack names, host bridges, the local registry endpoint,
and NICo Kubernetes resources use fixed names.

The behavioral DPU disk does not embed a control-plane CA. After attaching
NICo, deploy copies the public certificate from `cert-manager/site-root` to
`nico-pxe` as `/forge-boot-artifacts/blobs/internal/site-root.pem`. On its first
boot, the PXE-installed DPU downloads that certificate, validates it as the
live NICo API trust root, and atomically installs it before starting the DHCP
server and DPU agent. Enrollment readiness also requires the issued Machine
certificate to verify against that root and the agent to have delivered its
DHCP and host configurations.

The install operation enables systemd user lingering before daemon setup and
records a workspace marker only when DANTE changed the setting. Destroy and
uninstall disable lingering only with a valid marker for the current user.
Daemon setup must emit `User lingering: enabled (<username>)` before it is
accepted. On ARM64 hosts, install probes KVM on each available CPU, selects a
homogeneous MIDR group, applies that group to the daemon with a systemd
`CPUAffinity=` drop-in, and verifies the running daemon inherited the expected
affinity. Uninstall removes the DANTE-owned drop-in and any launcher left by
the older affinity implementation.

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
