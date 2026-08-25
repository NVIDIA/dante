<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Deploy NICo VMs Task

## Overview

`deploy-nico-vms` creates the complete 12-VM NICo managed-host lab on the
configured SSH host. Network creation and Multus attachment are part of this
task; there is no separate create-network task.

Before its first stateful `vm` command, the task verifies the user daemon that
`install-nico-vm-prereqs` installed and requires `vm-daemon.service` to be
active. Deploy does not reinstall or restart the daemon.

The task stages content-addressed, source-only Packer and orchestration assets
embedded in DANTE, then performs these mandatory phases:

1. Validate the workspace-local `vm` executable and user daemon, Docker Buildx,
   Packer, the registry on `127.0.0.1:5000`, Kubernetes access, and exactly one
   ready Kubernetes node. On every supported host, run no-cache Buildx stages
   that execute `/bin/true` in pinned amd64 and arm64 Debian build containers
   to prove the active builder can execute both image-build target platforms
   before starting image builds.
2. Rebuild the real ARM64 NICo Scout, DPU agent, and DHCP server from the
   configured source checkout, replacing fixed `nico-local` registry tags.
3. Stream the Linux/arm64 `nico-hardware-shim`, `nico-flint`, and systemd unit
   built from DANTE's vendored `src/devtech-dpu-shim` source. The real DPU-agent
   image performs its own init-container bootstrap and registration.
4. Reuse matching VM images from the workspace state when available. Otherwise,
   run `vm build` and `vm stack build`, then record input digests for subsequent
   DANTE runs.
5. Build ARM64 PXE artifacts and run `vm stack up` for three hosts, three DPUs,
   three host BMCs, and three DPU BMCs.
6. Export five VM networks to host bridges.
7. Attach NICo DHCP, BMC proxy, PXE, API, and relay workloads to the exported
   BMC-admin and fabric networks, and seed the fixed development BMC and UEFI
   credentials Site Explorer requires for the VM lab.
8. Verify all 12 VMs, five exported networks, native daemon BMC power control,
   exact Multus addresses, NICo rollout status, and PXE artifact availability.

Before changing NICo, the task snapshots every ConfigMap, Deployment,
NetworkAttachmentDefinition, and Site Explorer Vault credential it owns or
patches. `destroy-nico-vms` uses that snapshot to restore the pre-deploy state
exactly. The Vault token remains inside the target host and Vault pod pipeline;
it is never logged by DANTE. The generic Multus addon is installed and
validated by `deploy-nico-microk8s`; this task owns only the NICo-specific
attachments that consume it.
After taking the snapshot, deploy enables NICo's test-only insecure discovery
mode, temporarily reconciles `networks.admin` to `192.168.49.0/24`, and adds
the `networks.nico-local-bmc-underlay` site network at `192.168.50.0/24` when
that prefix is absent. Reusing the canonical `networks.admin` identity is
required: the VM host boot MAC is first learned through DHCP and later reported
through Redfish, and NICo rejects those observations when they name different
segments. These networks let NICo map the VM DHCP relay addresses to Site
network segments during Machine discovery.
It also sets Site Explorer's target port to `8443`, where the nico-local BMC
mock serves Redfish.
An existing underlay with either prefix is retained; a conflicting table with
a DANTE-owned name is rejected instead of overwritten.

The Ubuntu VM host and the single-node MicroK8s NICo host must be the same SSH
target for this initial implementation because Multus consumes host-local
bridges. Both x86_64 and ARM64 hosts are supported. On ARM64, the x86 host and
BMC guest images use QEMU TCG and build more slowly; ARM64 DPU guests use KVM.

This task stops at the pre-provision boundary. The separate
`exercise-nico-machine-flow` task uses the returned deterministic topology to
register Expected Machines, drive DPU PXE installation and enrollment, prove a
NICo power action, and launch an on-demand Machine validation. Fixed VM,
bridge, systemd-unit, registry, and Kubernetes resource names permit one NICo
VM lab per SSH host.

## Parameters

| Parameter | Type | Default | Required | Description |
| --- | --- | --- | --- | --- |
| `skip` | boolean | `false` | No | Skip VM deployment. |
| `working_directory` | string | Result from `install-nico-vm-prereqs` | Conditional | Absolute remote NICo VM workspace. |
| `infra_controller_path` | string | Result from `configure-nico` | Conditional | Remote unified infra-controller checkout used by image and PXE builders. |
| `kubeconfig_path` | string | Result from `deploy-nico-microk8s` | Conditional | Remote kubeconfig for the single ready NICo node. |
| `kubectl_path` | string | `/snap/microk8s/current/kubectl` | No | Remote kubectl executable. |
| `bmc_image` | string | Embedded script default | No | Existing BMC mock image consumed by the stack. Setting it skips the local BMC image build. |
| `dpu_agent_image` | string | Embedded script default | No | Existing ARM64 NICo DPU agent image consumed by DPU VMs. Setting it skips the local agent image build. |
| `dhcp_server_image` | string | Embedded script default | No | Existing ARM64 NICo DHCP server image consumed inside the DPU VMs. Setting it skips the local DHCP image build. |
| `pxe_artifact_image` | string | Embedded script default | No | Destination image built from the current DPU disk and injected into NICo PXE. |
| `pxe_builder_base_image` | string | Native Debian Trixie image | No | PXE builder base image. The multi-architecture default runs natively and supplies the recent systemd tooling mkosi requires without QEMU user emulation. |
| `pxe_artifact_base_image` | string | Canonical `nico` image from `build-nico-images` | Conditional | Base for the generated native-architecture PXE artifact image. The image and its TFTP binary match the build host and single-node NICo cluster architecture. Set this when the workflow does not run `build-nico-images` first or when using a separately published Core image. If DANTE deployed that registry on the build host, the final host-side Docker build uses its loopback endpoint so an insecure local registry is not mistaken for HTTPS. This remains independent from the native-architecture builder base. |
| `core_image` | string | Embedded script default | No | NICo Core image copied into the DPU agent image. |
| `runtime_image` | string | Embedded script default | No | Runtime base image for the DPU agent image. |
| `sudo_password` | string | `ssh.password` | No | Password used for host bridge changes. Passwordless sudo is used when empty. |

Unless an explicit prebuilt BMC, DPU-agent, or DHCP-server container image is
supplied, deploy invokes the corresponding source build even when its fixed
registry tag already exists. VM disk images are different: DPU and stack images
in `<working_directory>/state` are reused when their recorded inputs still
match. Removing the VM directory clears those cached images and forces a clean
VM rebuild.

## Example

```yaml
tasks:
  deploy-nico-vms:
    working_directory: /home/username1/nico/vm
    infra_controller_path: /home/username1/nico/infra-controller-fork
    kubeconfig_path: /home/username1/.kube/config
```

## Output

The result records the workspace-local executable, VM state, immutable example
asset and DPU-tool directories with their SHA-256 digests, stack file, VM
count, Multus attachment status, and the three deterministic managed-host
identity records consumed by `exercise-nico-machine-flow`.
