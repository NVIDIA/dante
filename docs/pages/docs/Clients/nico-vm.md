<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# NICo VM Client

The `nico_vm` client prepares the host runtime and the DPF VM deployment inputs. VM provisioning uses the official NVIDIA BFB through the guest BMC and RShim. DPF owns DPU installation and service deployment.

| Operation | Purpose |
| --- | --- |
| `Install` / `ConfigureExistingRuntime` | Install or configure the VM client, daemon, host policy, and required tools. |
| `BuildVMImages` | Build the five ARM64 DPF disks with Packer. |
| `BuildVMRuntime` | Package host PXE, unchanged BFB, CNI, and runtime proxies. |
| `DPFSupportImageInventory` / `DPFBuildSupportImages` | Resolve or build the DPF BMC and CNI containers. |
| `DPFPXEImageInventory` / `DPFBuildPXEImages` | Resolve or prepare the host PXE builder and static artifacts. |
| `DPFArchive` | Package the embedded DPF source and DANTE adapters with verified checksums. |
| `ObserveDPF` | Observe controller-owned provisioning and readiness. |
| `Uninstall` | Remove DANTE-owned runtime changes after the DPF stack is destroyed. |

Build and configuration parameters are documented in [Build NICo VM Images](../Tasks/build-nico-vm-images.md), [Build NICo VM Runtime](../Tasks/build-nico-vm-runtime.md), and the VM lifecycle sections of [Deploy NICo](../Tasks/deploy-nico.md) and [Destroy NICo](../Tasks/destroy-nico.md).

The default topology contains three hosts, three DPUs, six BMCs, and one ToR. The source snapshot supplies virtual devices and platform configuration; the DPU operating system and vendor OVS come from the official BFB. Flavor configuration initializes the virtual-board networking and OVS topology.

Published disk catalogs contain `host-blank`, `host-os`, `dpu-target`, `fabric`, and `bmc-arm64`, all selected by immutable digest. A restored BMC must match the RShim installation inputs. Runtime receipts cover the complete deployment artifacts before activation.

The client supports local and SSH execution. In dry-run mode it validates configuration and records intended actions. Workspaces and runtime teardown retain ownership checks; the DPF orchestrator removes prerequisites before the VM stack, then restores owned attachments.

Daemon setup makes up to three attempts when starting the user daemon fails, waiting two seconds between attempts so an exiting daemon can release its lock. Other setup errors fail immediately. Successful setup must still confirm user lingering and pass the existing daemon process, KVM affinity, group, and native QEMU checks.
