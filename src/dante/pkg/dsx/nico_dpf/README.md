<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# NICo DPF assets

This package owns the DPF stack YAML and DPU image inputs under `assets`.
Shared BMC images, simulator source/patches, workers, ToR, native devices,
host adapters, archive validation, and staging live in `../nico_vm`.
`nico_vm.DPFArchive` assembles the DPF profile with those shared inputs.
There is one BMC implementation and build recipe for both profiles, supporting
x86_64 and aarch64 guests. DPF selects its listener port and firmware values
through the stack environment.

The shared source manifest is `../nico_vm/assets/reference/manifest.json`.
It validates imported file hashes before archiving. Generated images, caches,
upstream test trees and documentation, obsolete BMC recipes, and NICo service
image recipes are excluded, apart from the retained boot-network and flavor
regressions. DANTE builds NICo services with `build-nico-images`; the DPU-agent
image installs official checksum-pinned MFT instead of a simulated flint helper.
Stock HBN chart 3.4.0, HBN image `3.4.0-doca3.4.0`, the unchanged vendor OVS CNI,
and the `nico-local-doca-on-v1` flavor provide the native DPDK/DOCA path.
Go build inputs use `.txt` on disk and regain their original names in archives.

The lifecycle tasks own execution in their `dpf.go` and `scripts/dpf.sh`
files through the existing SSH client. Configure `prepare-nico-dpf.bmc` to
select the shared simulator source; see the [NICo VM client documentation](../../../../../docs/pages/docs/Clients/nico-vm.md#shared-bmc-source).

Preparation configures a 13-VM topology on the single-node MicroK8s host: a ToR
and three groups of host, DPU, host BMC, and DPU BMC. The stack uses native mlx5 devices and one shared board power controller per
host/DPU pair. Each DPU has two PCI functions (`0000:03:00.0` and
`0000:03:00.1`) attached directly to the two ToR uplink networks. Virtio boot
links are isolated from those uplinks. The host observes board power; the DPU
chip attachment ensures it is on. Both BMCs retain their explicit power targets.
Each shared mlx5 device sets `num_vfs: "16"` to match the bundled DPF flavor's
`NUM_OF_VFS=16`. The device owns this setting and rejects conflicting
`mlxconfig` writes; omitting it selects the device default of two VFs and blocks
the flavor's NVConfig provisioning step.
The recipes install pinned vendor driver, DOCA and MFT packages. The retired
`mft_arm64_package_path` and `mft_host_package_path` settings must be removed
from older workspaces.

The ToR fabric link reaches the MicroK8s host through the owned
`nico-vm-fabric` bridge on `10.125.0.0/30`. Setup configures MetalLB BGP to the
ToR; after DPU provisioning, observed admin host routes select that gateway.
Conflicting host routes are rejected, and teardown removes owned routes with
the fabric bridge and restores the recorded Kubernetes resources.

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

The active reference is imported from vmctl `main` revision
`3e02290b264c34c56db73a82aeca632aeb782750`. Its stack
format is 0.6. Runtime
provenance and retained DANTE adaptations are documented in `src/vm/UPSTREAM.md`.
The redundant historical `assets/native_reference` copy has been removed.

The adapter rewrites Go module paths only in the staged runtime source so both
native device modules compile against DANTE's embedded SDK. The vendor driver,
DMA kernel helper, native DOCA/OVS runtime, renderer, firmware and image
recipes come from the same captured source. The former virtio-only HWE/RXE
adaptation is removed. The DPU provisioner and compiled helper inputs are staged
inside the base image recipe directory so their contents participate in caching.
Rebuild affected DPU/BFB images and recreate the workspace to adopt this topology.

## Preparing the first native-device test

Use `docs/examples/dsx/dante-nico-dpf.yaml` as the workspace template. Set the
SSH target, source paths, and immutable NICo image tag for a dedicated test site.
The MicroK8s control plane, which DANTE installs when it is absent, remains on the test host; no control-plane
VM is created. Do not use the upstream `run.sh` or `test.sh` for this adapted
workspace: those own a standalone control-plane VM.

| Requirement | Expected value |
| --- | --- |
| Modeled machines | Three worker hosts, three DPUs, six BMCs, one ToR |
| Worker/DPU memory | 32 GiB per worker and 12 GiB per DPU: 132 GiB total, plus BMCs, ToR, control plane and build headroom |
| Runtime | Matching DANTE-built vm client, daemon, and native QEMU frontend installed by the workflow |
| DPU compiler | `aarch64-linux-gnu-gcc` for the CGO packet backend |
| Worker boot | Ordinary native KVM with workflow-installed firmware; the DPF enrollment profile does not enable nested VMaaS virtualization |
| DPF site networks | Admin `192.168.49.0/24`, OOB `192.168.50.0/24`, fabric `10.120.0.0/24` |
| Existing deployment | Destroy the prior owned DPF workspace before preparing changed inputs; retain its old binary and artifacts for recovery |

Local validation from the repository root:

```sh
just dante-build
just nico-vm-tools-build
just dante-vet
(cd src/vm && go test ./...)
(cd src/dante && go test ./pkg/dsx/nico_dpf ./pkg/dsx/nico_vm ./pkg/dsx/nico_lab ./pkg/config ./tasks/deploy_nico/... ./tasks/destroy_nico/...)
```

The adapter suite compiles both device modules against the actual SDK embedded
by the vendored vm source, renders all three pairs, executes first-boot NIC
renaming against that topology, and checks image inputs and cleanup ordering.
It never starts VMs or contacts Kubernetes. Helm must be runnable for chart tests.

Before a live run, validate a copy of the workspace with
`global.exec_mode: dry-run`, `global.block_on_exit: always`,
`global.visualizer.enabled: true`, and `tofu.iac_directory` set to the absolute
DANTE `iac` directory. Run the selected workflow with:

```sh
./src/dante/dante execute --workspace /absolute/path/to/test-workspace --config dante.yaml --workflow deploy-nico-dpf
```

For a source-tree run, point `DANTE_NICO_VM_TOOLS_DIR` at the absolute
`src/nico-vm-tools` directory built above; packaged DANTE images already carry
these tools. This selects binaries, not workflow runtime settings. A workspace
can instead set `install-nico-vm-prereqs.local_vm_binary_path` and
`vm_binary_sha256` to the freshly built binary for its target architecture.
Do not reuse a pre-refresh vm binary with the new device snapshot.

For live testing, use the standard-mode workspace on a disposable test host.
Changes to the vm runtime itself require the vm repository's `deploy-vmctl-vm`
disposable-VM workflow, including nested KVM and cleanup; do not replace the
development host's daemon to test this branch.

Acceptance must establish all of the following on a fresh deployment:

1. Thirteen VMs with no standalone NICo VM; each pair uses its own power and mlx5 devices.
2. Native `p0` and `p1` discovery and switchdev; direct native uplinks to
   the ToR, stock HBN with DOCA/DPDK, and routed PXE/service BGP.
3. All three DPUs provision through the existing NICo/DPF services and show
   fresh external FMDS activity; all three workers discover and initialize.
4. BMC firmware/media checks and DPU Redfish restart recovery. Repeat for each
   pair and verify the board power policy does not affect another pair.
5. Tenant traffic, MTU and restart recovery. The upstream two-host tenant
   check does not establish third-host isolation or ACL enforcement.
6. Ordered teardown: remove DPF prerequisites, remove the owned VM stack,
   restore owned control-plane changes, and withdraw owned network exports.

The captured upstream README explicitly leaves clean unassisted full E2E
acceptance incomplete. Passing source/build tests is readiness to attempt the
fresh deployment, not evidence that this acceptance sequence passed.
