<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Deploy NICo VMs Task

## Overview

With `dpf.enabled: true`, this task starts the prepared DPF VM stack
on the existing MicroK8s host: 13 VMs, including a ToR and three
host/DPU/BMC groups. Run [prepare-nico-dpf](prepare-nico-dpf.md) before DPF
prerequisites and Core. Use `machines: 3`; the prepared
DPF configuration supplies images, Kubernetes access, and networking. This task
finishes lab setup before enrollment: public CA publication, tenant control-plane
readiness, Multus CRD synchronization, Flannel interface selection, native topology
checks, and readiness of the selected built BFB. Then run
[exercise-nico-machine-flow](exercise-nico-machine-flow.md) with `dpf.enabled: true`
and `register_only: false` to register Expected Machines and observe DPF
provisioning. Other image and attachment options below configure the non-DPF path.

DANTE advertises the host's OOB address `192.168.50.250:16443` to DPF,
avoiding the `10.0.2.15` address reused inside nested guests. It preserves the
MicroK8s CA and existing certificate SANs, adds the OOB SAN when needed, and
verifies API health using that CA before updating DPF. Refreshing the server
certificate briefly restarts MicroK8s API services. The additional SAN remains
in the certificate template after DPF teardown.

For an already activated deployment, reconcile only this endpoint with:

```yaml
tasks:
  deploy-nico-vms:
    working_directory: /home/vm/nico/vm
    machines: 3
    dpf:
      enabled: true
      control_plane_only: true
```

Run `dante execute --workspace <workspace> --config <config.yaml> --task deploy-nico-vms`.
Keep the normal global Visualizer and `block_on_exit: always` settings in that
configuration. This mode does not start VMs, change existing guest bootstrap
files, or reset failed provisioning resources. Controllers continue independently;
existing terminal errors may still require a separate recovery operation.
Its result sets `control_plane_only: true` and does not claim VM readiness.

Deployment waits up to twenty minutes for the selected BFB to become Ready
before enrollment. It checks that the BFB URL matches the built DPU image and
that the selection remains unchanged while waiting.
The expected URL ends in `disk.bfb`. On resume, DANTE stages its current setup
validation scripts while retaining the prepared image recipes and configuration.
The task also ensures forwarding within its owned admin, OOB, and fabric bridges
when Docker's host forwarding policy would otherwise drop bridged traffic.
Cleanup removes these bridge-specific rules without changing the host policy.

Before starting VMs, initial attachment uses guarded flavor initialization:
it requires no enrolled hardware, stops NICo, releases only NICo-owned future
deployment references, and restores NICo after replacing the immutable virtual
hardware flavor. Machine flow later observes provisioning without changing
that flavor or the deployed service configuration.

The DPF actions run from this task's embedded script through the existing SSH
client, including streamed output and dry-run recording.

Omitting `dpf` retains the following existing managed-host workflow.

`deploy-nico-vms` creates a scalable NICo managed-host lab on the configured
SSH host. With `machines: M`, it creates `4M` guests (a host, DPU, host BMC,
and DPU BMC per group) and `M+2` networks (`bmc-admin`, `fabric`, and one
`host-link` per group). Network creation and Multus attachment are part of this
task; there is no separate create-network task.

`force_inject: N` partitions those groups without changing their total count.
Groups `1..N` boot the prepared DPU-agent disk. After each DPU obtains its real
DHCP-created Machine-interface ID, DANTE calls Forge `DiscoverMachine` directly
with `create_machine: true`; the stock DPU agent then binds to the created
Machine and obtains its own certificate. Groups `N+1..M` boot blank DPU targets
and are returned for `exercise-nico-machine-flow` to onboard through Expected
Machines, Site Explorer/Redfish, PXE/Scout, and DPU enrollment. The forced path
does not run Site Explorer, make Redfish calls, or boot Scout, so both distinct
paths can be exercised in one workflow.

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
3. Stream the Linux/amd64 `vm-bmc-virsh` adapter built from DANTE's refreshed
   vmctl source and the Linux/arm64 `nico-hardware-shim`, `nico-flint`, and
   systemd unit built from `src/devtech-dpu-shim`. The real DPU-agent image
   performs its own init-container bootstrap and registration.
4. Reuse matching VM images from the workspace state when available. Otherwise,
   run `vm build` and `vm stack build`, then record input digests for subsequent
   DANTE runs.
5. Render the requested topology and build ARM64 PXE artifacts. When `N` is
   nonzero, initially run `vm stack up` for the `4M-2N` guests that do not
   include the directly injected DPUs or their DPU BMCs. This creates the
   complete network topology without allowing those DPUs to consume their
   one-shot first boot before NICo is reachable. An incomplete prior direct
   first boot is removed through a DPU-only manifest before this phase; a
   previously verified deployment with the same complete-manifest digest is
   reused without recreating healthy guests.
6. Export `M+2` VM networks to host bridges.
7. Attach NICo DHCP, BMC proxy, PXE, API, and relay workloads to the exported
   BMC-admin and fabric networks, and seed the fixed development BMC and UEFI
   credentials Site Explorer requires for the VM lab. Each BMC runs the
   patched generated `bmc-mock` inventory with the Core-compatible BMC, UEFI,
   CEC, and NIC firmware versions; Redfish power and one-shot PXE boot requests
   flow through the bounded virsh adapter to the native VM daemon. The relay also exposes
   the host registry at `192.168.49.1:5000`, allowing DPU guests to pull the
   agent and DHCP images over their Multus-backed admin network. Deploy disables
   `[site_explorer].create_machines` before restarting NICo so the first `N`
   DPUs are allowed to use the direct Machine-creation contract. The
   later lifecycle task uses Forge's API for the per-MAC credentials of groups
   `N+1..M`. Once those workloads are ready, publish the active public
   `cert-manager/site-root` certificate at NICo PXE's
   `/public/blobs/internal/site-root.pem` endpoint.
8. After the attachment rollouts report ready, apply the complete manifest to
   create the deferred DPU and DPU-BMC pairs. The final topology contains all
   `4M` VMs. Each PXE-installed behavioral DPU downloads and validates the
   published root before starting its NICo services; the DPU image contains no
   build-time control-plane CA. Wait only for the first `N` DPUs to obtain Machine-interface IDs, issue one
   short-lived client identity from NICo Vault, and call Forge
   `DiscoverMachine(create_machine=true)` for those DPUs. The request uses the
   same deterministic BlueField DMI serials and factory MAC addresses that the
   real agent reports. Revoke the temporary client identity immediately after
   the calls.
9. Verify all `4M` VMs, `M+2` exported networks, admin DHCP leases, registry
   relay reachability from every DPU, native daemon BMC power control, exact
   Multus addresses, NICo rollout status, PXE artifact availability, and NICo-
   issued Machine certificates for all `N` directly injected DPU agents. Each
   certificate must verify against the PXE-published site root, and enrollment
   is not ready until the agent has delivered active DHCP and host configuration.

PXE artifacts keep NICo's standard `qcow-imager.efi` unchanged for image-based
tenant OS installation. The VM-only DPU installer is published separately as
`nico-local-dpu-imager.efi`; `exercise-nico-machine-flow` selects it through
the DPU's boot override. Host discovery and pings from a preinstalled guest OS
do not validate blank-disk tenant OS installation.

Before changing NICo, the task snapshots every ConfigMap, Deployment,
NetworkAttachmentDefinition, and Site Explorer Vault credential it owns or
patches, including all `M` deterministic per-MAC DPU root credentials.
`destroy-nico-vms` uses that snapshot to restore the pre-deploy state exactly.
The Vault token remains inside the target host and pod pipeline. Issued client
key material and credential values remain in process memory only; none are
logged or stored in DANTE results. The generic Multus addon is installed and
validated by `deploy-nico-microk8s`; this task owns only the NICo-specific
attachments that consume it.
NICo creates configuration-defined NetworkSegments only during initial database
bootstrap. The control plane must therefore be deployed through
`prepare-nico-lab-config` with `lab_admin_cidr: 192.168.49.0/24` and
`lab_oob_cidr: 192.168.50.0/24`; deploy fails before changing NICo if either
network is absent. After taking the snapshot, deploy enables NICo's test-only
insecure discovery mode and idempotently reconciles those already-bootstrapped
network definitions. Reusing the canonical `networks.admin` identity is
required: the VM host boot MAC is first learned through DHCP and later reported
through Redfish, and NICo rejects those observations when they name different
segments. These networks let NICo map the VM DHCP relay addresses to Site
network segments during Machine discovery.
It also sets Site Explorer's target port to `8443`, where the nico-local BMC
mock serves Redfish. Site Explorer Machine creation stays disabled until
`exercise-nico-machine-flow` has created the `M-N` Expected Machines. That task
then enables the live setting through Forge; `destroy-nico-vms` restores the
exact pre-deploy ConfigMap.
An existing underlay with either prefix is retained; a conflicting table with
a DANTE-owned name is rejected instead of overwritten. The canonical generated
workspace keeps MetalLB service ranges outside both VM discovery CIDRs.

The Ubuntu VM host and the single-node MicroK8s NICo host must be the same SSH
target for this initial implementation because Multus consumes host-local
bridges. Both x86_64 and ARM64 hosts are supported. On ARM64, the x86 host and
BMC guest images use QEMU TCG and build more slowly; ARM64 DPU guests use KVM.

This task completes direct registration for groups `1..N` and stops the other
groups at the pre-provision boundary. The separate
`exercise-nico-machine-flow` task uses the returned partitioned topology to
register Expected Machines for `N+1..M`, drive their DPU PXE installation and
enrollment, prove a NICo power action, and launch an on-demand Machine
validation. Fixed VM,
bridge, systemd-unit, registry, and Kubernetes resource names permit one NICo
VM lab per SSH host.

## Parameters

DPF deployment uses `skip`, `working_directory`, `machines`, and `dpf.enabled`.
Its source checkout, Kubernetes access, images, and networking come from
`prepare-nico-dpf`. The other parameters configure the non-DPF deployment.

| Parameter | Type | Default | Required | Description |
| --- | --- | --- | --- | --- |
| `skip` | boolean | `false` | No | Skip VM deployment. |
| `dpf.enabled` | boolean | `false` | No | Deploy the prepared 13-VM DPF stack on existing MicroK8s; requires three machines. |
| `dpf.control_plane_only` | boolean | `false` | No | Reconcile the API endpoint and server certificate of an activated DPF deployment without operating on VMs or retrying provisioning. |
| `working_directory` | string | Result from `prepare-nico-dpf`, then `install-nico-vm-prereqs` | Conditional | Absolute remote NICo VM workspace. |
| `infra_controller_path` | string | Result from `configure-nico` | Conditional | Remote unified infra-controller checkout used by image and PXE builders. |
| `kubeconfig_path` | string | Result from `deploy-nico-microk8s` | Conditional | Remote kubeconfig for the single ready NICo node. |
| `kubectl_path` | string | `/snap/microk8s/current/kubectl` | No | Remote kubectl executable. |
| `bmc_image` | string | Embedded script default | No | Existing BMC mock image consumed by the stack. Setting it skips the local BMC image build. |
| `dpu_agent_image` | string | Embedded script default | No | Existing ARM64 NICo DPU agent image consumed by DPU VMs. Setting it skips the local agent image build. |
| `dhcp_server_image` | string | Embedded script default | No | Existing ARM64 NICo DHCP server image consumed inside the DPU VMs. Setting it skips the local DHCP image build. |
| `pxe_artifact_image` | string | Embedded script default | No | Destination image built from the current DPU disk and injected into NICo PXE. |
| `pxe_builder_base_image` | string | Native Debian Trixie image | No | PXE builder base image. The multi-architecture default runs natively and supplies the recent systemd tooling mkosi requires without QEMU user emulation. |
| `pxe_artifact_base_image` | string | `boot-artifacts-aarch64` from `build-nico-images` | Conditional | Base containing the ARM boot artifacts for the generated PXE image. Use `build-nico-images.target: images-arm64` to publish it without building x86 images. Set this explicitly when using separately published ARM boot artifacts or when the workflow does not build them first. If DANTE deployed the registry on the build host, the final host-side Docker build uses its loopback endpoint. This remains independent from the native-architecture builder base. |
| `core_image` | string | Embedded script default | No | NICo Core image copied into the DPU agent image. |
| `runtime_image` | string | Embedded script default | No | Runtime base image for the DPU agent image. |
| `machines` | integer | `3` | No | Managed-host groups to create (`M`). Without DPF, produces `4M` VMs and `M+2` networks, with a valid range of 1–99. DPF requires `3` and adds a ToR for 13 VMs. |
| `force_inject` | integer | `0` | No | Leading groups to create with DANTE's direct Forge discovery call, then bind with the stock DPU agent (`N`). This path does not run Site Explorer, Redfish, or Scout. Valid range: 0–`machines`; the remaining `M-N` groups are reserved for full lifecycle onboarding. |
| `dpu_factory_bmc_password` | string | `0penBmc` | No | Factory root password exposed by each disposable DPU BMC and seeded as NICo's global DPU factory default. |
| `sudo_password` | string | `ssh.password` | No | Password used for host bridge changes. Passwordless sudo is used when empty. |

For non-DPF deployments, deploy builds the BMC, DPU-agent, and DHCP-server images
unless a prebuilt image is supplied, even when a fixed registry tag already
exists. VM disk images are different: DPU and stack images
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
    machines: 3
    force_inject: 1
```

## Output

With DPF enabled, the result records `dpf_enabled: true`, the workspace-local
executable and VM state paths, DPF asset directory, stack path, `vm_count: 13`,
`machine_count: 3`, Multus attachment status, and the three managed-host
identities used for Expected Machine enrollment. The asset digest is copied
from `prepare-nico-dpf` when its result is available.

Without DPF, the result records the workspace-local executable, VM state,
immutable example asset and DPU-tool directories with their SHA-256 digests, stack file, VM
count, machine count, direct-injection count, Multus attachment status, and all
deterministic managed-host identity records. Each record says whether it was
directly injected so `exercise-nico-machine-flow` consumes exactly `M-N` groups.
