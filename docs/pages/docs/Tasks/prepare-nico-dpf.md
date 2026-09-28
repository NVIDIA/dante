<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Prepare NICo DPF Task

`prepare-nico-dpf` prepares DPF images and networking for DANTE's existing,
single-node MicroK8s cluster on the VM host. The topology contains a ToR and
three groups of host, DPU, host BMC, and DPU BMC: 13 VMs. DPF is enabled by default.

Run after `build-nico-images`, `prepare-nico-lab-config`, `configure-nico`, and
`install-nico-vm-prereqs`, and **before** `deploy-nico-prerequisites` and
`deploy-nico-core`. The task exports the admin, OOB, and fabric networks,
builds boot/install images and the pinned OVS CNI, publishes the images and
the HBN and DPU hardware charts, and updates the prepared Core values
with the modeled BF3 BFB and service settings. These two hardware chart versions
are pinned in the build assets; `dpf.chart_version` controls the four NICo service charts.
The image build includes the native mlx5 DPU agent, linked statically for ARM64,
and official MFT packages. Hosts and DPUs attach to the same logical mlx5 device
with stock Linux drivers on the hosts. DPU images use Ubuntu 24.04, the 6.8
generic kernel, and the pinned DOCA 3.2.3 vendor mlx5 driver
(`25.10.OFED.25.10.3.1.8.1-1`) for representor miss metering and fwctl.
The image build installs checksum-verified external runtime packages and verifies
that the vendor module is selected; vendor kernel source is not bundled into
DANTE. The DPU build disk is 16 GiB to accommodate DKMS compilation.
The Ethernet-only image disables `openibd` and blacklists `mlx5_ib`;
`mlx5_core` loads through normal PCI discovery.
It also builds the pinned, patched BMC simulator and publishes its
exact tag for all six BMC guests. This image supplies the virtual-media boot and
firmware behavior required for DPF; the ordinary NICo BMC image cannot replace it.
Publication uses Skopeo's explicit HTTP transport to the configured lab registry.
The compiled BMC helper is staged inside its image recipe so changes to its
virtual-media protocol invalidate the VM image cache.
The original Core values are retained under `dpf/runtime/backups`.

Use a dedicated NICo lab site with admin `192.168.49.0/24`, OOB
`192.168.50.0/24`, and fabric `10.120.0.0/24`. This configures a new NICo site;
it does not migrate an existing site's database network allocation. MicroK8s
itself is reused. Only one such VM lab can use the host's fixed bridge names.
The three prepared networks are external dependencies of the VM stack. DANTE
checks their recorded IDs before startup and removes them during cleanup; the
stack owns the internal uplink and host links.

The runtime user needs KVM access, Docker, Helm with OCI support, and passwordless
sudo. Preparation uses `vm host setup --apply --development --native-devices --skip-deps`
to install the matching native QEMU frontend while retaining the workspace-local
executable. `install-nico-vm-prereqs` supplies its build dependencies and owns
the apt repository configuration, avoiding duplicate HashiCorp signing-key
entries. On x86 build hosts, the ARM64 guest agent requires
`aarch64-linux-gnu-gcc`. Official MFT packages are used on the remote host;
supply them explicitly with the parameters below, or leave them unset and
DANTE downloads the pinned build from NVIDIA's public CUDA apt repository and
caches it under the DPF artifact directory. The first build downloads Ubuntu, Go, DOCA/HBN,
and CNI inputs and can take hours; ARM64 DPUs use emulation on x86 hosts.
Preparation enables MicroK8s Multus when missing and gives the existing
MicroK8s control-plane node the standard `node-role.kubernetes.io/control-plane`
label required by DPF chart affinity. Both are retained during cleanup.
Preparation enables MicroK8s bootstrap-token authentication for DPF agent
certificate requests when missing, restarting the control-plane service before
prerequisite deployment. Cleanup removes only the setting added by this runtime;
preexisting settings remain unchanged, and conflicting settings stop preparation.
Preparation also verifies that the existing API certificate covers loopback and
the node's InternalIP, then suppresses MicroK8s certificate reissue on transient
DPF address changes. This prevents the certificate watcher from repeatedly
restarting the cluster. Cleanup removes only the certificate lock owned by this
runtime; an existing administrator lock is preserved. Update the cluster's API
certificate explicitly if its permanent address changes while this lab runs.

DPU first boot requests NICo's DPU cloud-init endpoint, falling back to the legacy
endpoint only on HTTP 404. Both paths require one unambiguous Machine-interface
ID before discovery continues.

## Parameters

| Parameter | Type | Default | Description |
| --- | --- | --- | --- |
| `skip` | boolean | `false` | Skip preparation. |
| `working_directory` | path | Install task result | Absolute remote VM workspace. |
| `source_path` | path | Configure or lab preparation result | Prepared NICo checkout containing Core values and PXE sources. |
| `kubeconfig_path` | path | MicroK8s deployment result | Remote kubeconfig for the existing cluster. |
| `kubectl_path` | path | `/snap/microk8s/current/kubectl` | Remote Kubernetes client. |
| `dpf.enabled` | boolean | `true` | Enable the modeled DPU preparation. |
| `dpf.registry` | string | DPF build result | Existing HTTP registry/repository prefix, e.g. `lab-host:5000/nico`. |
| `dpf.image_tag` | string | DPF build result | Published NICo and DPF image tag; use an immutable tag. |
| `dpf.chart_version` | string | DPF build result | Complete SemVer version of the four published DPF charts. |
| `dpf.scout_binary_path` | path | Build source's `target-arm64-local/aarch64-unknown-linux-gnu/release/forge-scout` | Remote ARM64 Scout binary. Without build results, resolves under `source_path`. |
| `dpf.pxe_artifact_base_image` | image | `<registry>/nico:<image_tag>` | Base for the combined runtime boot image; must support the host's container architecture. |
| `dpf.host_pxe_artifact_image` | image | `<registry>/boot-artifacts-x86_64:<image_tag>` | x86 Scout/iPXE artifacts, used only on x86 hosts. |
| `dpf.cni_artifacts_directory` | path | unset | Optional remote directory containing `cni-image.id`, `cni-image.ref`, and `cni-image.tar.gz` from the validated CNI build. Otherwise builds the pinned source. |
| `dpf.mft_arm64_package_path` | path | unset | Remote official MFT ARM64 `.deb` for the DPU; also used by ARM64 hosts. When unset, downloaded from NVIDIA's public CUDA apt repository and cached under the DPF artifact directory. |
| `dpf.mft_host_package_path` | path | unset | Remote official MFT AMD64 `.deb` on x86 hosts; ignored on ARM64. When unset, downloaded from NVIDIA's public CUDA apt repository and cached under the DPF artifact directory. |
| `dpf.pod_cidr` | CIDR | `10.1.0.0/16` | Actual MicroK8s IPv4 pod CIDR for the modeled BMC routing rule. Must not overlap lab networks. |

## Example

```yaml
tasks:
  install-nico-vm-prereqs:
    working_directory: /home/ubuntu/nico/vm
  prepare-nico-dpf:
    working_directory: /home/ubuntu/nico/vm
    source_path: /home/ubuntu/nico/infra-controller-dante-lab
    kubeconfig_path: /home/ubuntu/.kube/config
    dpf:
      enabled: true
      registry: lab-host:5000/nico
      image_tag: lab-20260911
      chart_version: 0.1.0
      mft_arm64_package_path: /home/ubuntu/nico/inputs/mft_4.34.1-25_arm64.deb
      pod_cidr: 10.1.0.0/16
```

See the complete [DPF workflow](https://github.com/NVIDIA/dante/blob/main/docs/examples/dsx/dante-nico-dpf.yaml)
for build, enrollment, provisioning, and cleanup order. For an x86 host, use
`build-nico-images.target: images-all` to include the x86 host PXE artifacts;
the example defaults to `images-arm64` for ARM64 hosts.

## Results and repeat runs

The result records the workspace, asset directory and SHA-256, stack path,
PXE image, `dpu_interface: nico-vm-oob`, and `dpu_cluster_vip: 192.168.50.232`.
PXE images share the configured base image repository and use
`<image_tag>-dpf-pxe-static` and `<image_tag>-dpf-pxe` tags.
CNI publication uses Skopeo with explicit HTTP transport and validates the
archive, image config, and registry manifest.
DPF-enabled prerequisite deployment inherits the interface and VIP unless
explicitly configured. Registry proxies make images reachable on the OOB
network and OCI charts reachable on the admin network.

Prepared inputs are pinned to an asset version and configuration. Changed inputs
require DPF cleanup before preparation can replace the runtime. Cleanup retains
the installed VM runtime and image cache; the next preparation recreates its
adapter directory. The prepared NICo checkout keeps its modeled Core values.

DPF build artifacts live under `<working_directory>/dpf/cache`, alongside the
disposable `dpf/runtime` directory. Runtime paths link to these retained files:

| Cache path | Contents and reuse |
| --- | --- |
| `mkosi/` | Downloaded packages, retained across asset and configuration changes. |
| `artifacts/<input-sha256>/` | Helper binaries, exported VM images, boot artifacts, install-image metadata, and completed CNI packages. Separate directories are selected by the asset manifest, build scripts, host architecture, configuration, and supplied CNI package contents. |
| `legacy/<id>/` | Build artifacts preserved from an older runtime layout. These are retained without automatically treating them as validated inputs for the new adapter. |

Normal DPF cleanup uses `destroy-nico-vms.remove_vm_dir: false` and retains this
cache. After DPF teardown, `uninstall-nico-vm-prereqs.remove_vm_dir: true` removes
the complete VM workspace, including the DPF cache. No separate DPF retention
flag is needed. On the first preparation after cleanup of an older deployment,
DANTE moves its mkosi cache into the retained location before deleting the old
runtime. Ownership records, Kubernetes backups, and deployment credentials remain
in the runtime and are recreated after cleanup.

Completed CNI packages are validated and republished on repeat builds. Keeping
these directories preserves package downloads and build outputs; preparation
still invokes the PXE builder, image exports, and publication steps. It does
not skip all image builds merely because artifact files exist.

The task uploads the build assets and runs its preparation script through the existing
SSH client. Dry-run records archive staging and preparation commands;
it does not build images, create VMs, or contact Kubernetes.
