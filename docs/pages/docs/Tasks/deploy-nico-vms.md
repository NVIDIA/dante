<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Deploy NICo VMs Task

## Overview

`deploy-nico-vms` creates the complete 12-VM NICo managed-host lab on the
configured SSH host. Network creation and Multus attachment are part of this
task; there is no separate create-network task.

The task stages content-addressed, source-only Packer and orchestration assets
embedded in DANTE, then performs these mandatory phases:

1. Validate the workspace-local `vm` executable, Docker Buildx, Packer,
   Kubernetes access, source checkouts, and exactly one ready Kubernetes node.
2. Cross-build the real ARM64 NICo Scout, DPU agent, and DHCP server.
3. Build both architectures from the `devtech-dpu-shim` checkout, including
   the ARM64 hardware shim, `nico-dpu-bootstrap`, and modeled `flint` binaries.
4. Run `vm build` and the required `vm stack build`.
5. Build ARM64 PXE artifacts and run `vm stack up` for three hosts, three DPUs,
   three host BMCs, and three DPU BMCs.
6. Export five VM networks to host bridges.
7. Enable the MicroK8s Multus addon when it is not already present.
8. Attach NICo DHCP, BMC proxy, PXE, API, and relay workloads to the exported
   BMC-admin and fabric networks.
9. Verify VM, network, bootstrap, Scout, agent, power-control, PXE, and NICo
   readiness.

Before changing NICo, the task snapshots every ConfigMap, Deployment, and
NetworkAttachmentDefinition it owns or patches. `destroy-nico-vms` uses that
snapshot to restore the pre-deploy state exactly. Multus is disabled on destroy
only when this task enabled it.

The Ubuntu x86_64 VM host and the single-node MicroK8s NICo host must be the
same SSH target for this initial implementation because Multus consumes
host-local bridges. This excludes an ARM64 DGX Spark as the VM host.

## Parameters

| Parameter | Type | Default | Required | Description |
| --- | --- | --- | --- | --- |
| `skip` | boolean | `false` | No | Skip VM deployment. |
| `working_directory` | string | Result from `install-nico-vm-prereqs` | Conditional | Absolute remote NICo VM workspace. |
| `infra_controller_path` | string | Result from `configure-nico` | Conditional | Remote unified infra-controller checkout used by image and PXE builders. |
| `hardware_shim_path` | string | None | Yes | Remote `devtech-dpu-shim` checkout used to build the ARM64 hardware shim, DPU bootstrap and `flint` helpers, host discovery, Redfish overlay, and power controller. |
| `kubeconfig_path` | string | Result from `deploy-nico-microk8s` | Conditional | Remote kubeconfig for the single ready NICo node. |
| `kubectl_path` | string | `/snap/microk8s/current/kubectl` | No | Remote kubectl executable. |
| `bmc_image` | string | Embedded script default | No | Existing BMC mock image consumed by the stack. Setting it skips the local BMC image build. |
| `dpu_agent_image` | string | Embedded script default | No | Existing ARM64 NICo DPU agent image consumed by DPU VMs. Setting it skips the local agent image build. |
| `dhcp_server_image` | string | Embedded script default | No | Existing ARM64 NICo DHCP server image consumed inside the DPU VMs. Setting it skips the local DHCP image build. |
| `pxe_artifact_image` | string | Embedded script default | No | Destination image built from the current DPU disk and injected into NICo PXE. |
| `pxe_builder_base_image` | string | Embedded script default | No | PXE builder base image. |
| `pxe_artifact_base_image` | string | Embedded script default | No | Generated PXE artifact base image. |
| `core_image` | string | Embedded script default | No | NICo Core image copied into the DPU agent image. |
| `runtime_image` | string | Embedded script default | No | Runtime base image for the DPU agent image. |
| `sudo_password` | string | `ssh.password` | No | Password used for Multus and host bridge changes. Passwordless sudo is used when empty. |

## Example

```yaml
tasks:
  deploy-nico-vms:
    working_directory: /home/devtech1/nico/vm
    infra_controller_path: /home/devtech1/nico/infra-controller-fork
    hardware_shim_path: /home/devtech1/nico/devtech-dpu-shim
    kubeconfig_path: /home/devtech1/.kube/config
```

## Output

The result records the workspace-local executable, VM state, immutable asset
directory and SHA-256 digest, stack file, VM count, and Multus attachment
status.
