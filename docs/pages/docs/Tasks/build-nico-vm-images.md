<!-- SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved. -->
<!-- SPDX-License-Identifier: Apache-2.0 -->
# build-nico-vm-images

Build the embedded NICo DPF VM disks for an AMD64 or ARM64 host on the DANTE runner by default,
or on the configured SSH target with `local: false`. This task
uses the imported and adapted VM recipes, compiles their helper binaries, builds
the pinned mlx5 UEFI option ROM and native device packages. Repository mode
exports flattened DPU and host `.vmi` files. Stock-RShim mode exports only the
host disk; the genuine BFB installs the DPU OS later.
Set `dpu_boot_diagnostics: true` to include verbose dracut/systemd logging,
a 16 MiB kernel log buffer, an initramfs root debug shell on `ttyAMA0`, early
block-event capture, libblkid logging, and udev syscall tracing in the stock-BFB
flavor. The default is `false`. The option requires ARM64 `stock-rshim` mode.
It also applies when DANTE regenerates the flavor for managed-key installation.
Diagnostics start on the first installed-OS boot; tracing can change race timing.
Use the same selection in `prepare-nico-dpf.dpf.dpu_boot_diagnostics` when
preparing deployment. Inside `deploy-nico`, set the preparation option only;
the orchestrator passes it to the image build stage. Changing this option
requires matching prepared artifacts and fresh DPU provisioning.
It does not start the lab, install MicroK8s, or build service containers.
By default the BMC container must already be published; a cache miss fails
without a build. Explicit `build_support_images: true` prepares missing support
containers first; it does not build the NICo application service stack.

| Parameter | Default | Description |
| --- | --- | --- |
| `working_directory` | required | Dedicated local build workspace and VM state. |
| `architecture` | Build host | Native host architecture, `amd64` or `arm64`; it must match the selected Linux runner. |
| `bfb_mode` | `auto` | `auto` selects `stock-rshim` on ARM64 and `repository` on AMD64. `stock-rshim` requires ARM64 and `image_builder: packer`; its catalog contains five disks without `dpu-os`. `repository` builds six disks. The consolidated native bundle publisher explicitly selects `repository`. |
| `dpu_boot_diagnostics` | `false` | Enable stock-RShim initramfs root shell, verbose logging, block-event monitoring, libblkid logging, and udev syscall tracing. Must match the deployment preparation selection. |
| `dpu_memory_mib` | `12288` | Memory per stock-BFB DPU in MiB; must be positive. Use the same value in `prepare-nico-dpf.dpf.dpu_memory_mib`. |
| `shared_dpu_images` | Empty | Immutable `dpu-os` and `dpu-target` ARM64 disk references. Required for native AMD64 builds; the publication workflow supplies the matching completed ARM64 profile. |
| `source_path` | required | Prepared NICo checkout matching the selected image revision. |
| `vm_binary_path` | required | DANTE-built vm executable for the native runner. |
| `scout_binary_path` | required | ARM64 Scout extracted from the matching published build-artifacts container. |
| `registry` | required | Existing local HTTP registry/repository prefix for pulled BMC staging. |
| `image_tag` | required | Pinned NICo image revision. |
| `chart_version` | `1.0.0` | DPF service chart version recorded with the artifacts. `prepare-nico-dpf` binds only to artifacts recorded with its `dpf.chart_version`, so use the same value. |
| `image_registry` | global registry | Published BMC container source (NVCR by default). |
| `accelerator` | `auto` | Probe KVM by creating an empty VM; fall back to TCG software emulation when unavailable. Set `kvm` to require hardware acceleration or `tcg` to avoid KVM. |
| `image_builder` | `packer` | `packer` provisions booted guests over SSH. `native` provisions the reviewed host-architecture disk recipes in a matching privileged container without emulating package installation or compilation. |
| `native_builder_image` | Empty | Required for `image_builder: native`. Immutable Docker `repository@sha256:digest` reference, or a local `sha256:image-id`. Builder contents and provisioning sources participate in the VM cache identity. |
| `artifact_cache` | `false` | Honor `image_registry` portable artifact cache settings. Use with `rebuild: false` for cache reuse; publication additionally requires `image_registry.artifact_publish: true`. |
| `setup_daemon` | `false` | Install/restart the user VM daemon with the selected DANTE binary and configure ARM KVM affinity. Use on a prepared build host with no running workloads. |
| `rebuild` | `true` | Force rebuilding VM disks rather than reusing matching recipe cache entries. |

```yaml
global:
  block_on_exit: always
  visualizer: {enabled: true, host: 127.0.0.1, port: 8888}
  image_registry:
    repository: nvcr.io/0494871591892252/devtech-core
tasks:
  build-nico-vm-images:
    working_directory: /var/tmp/dante-native-vm-images
    source_path: /home/ubuntu/nico/infra-controller
    vm_binary_path: /home/ubuntu/dante/src/nico-vm-tools/linux-arm64/vm
    scout_binary_path: /var/tmp/dante-image-inputs/scout/forge-scout
    registry: 127.0.0.1:5000/nico
    image_tag: b2a72e643609a8c188d06fb31ee2781c638d6bf8
    bfb_mode: stock-rshim
    rebuild: true
workflows:
  build-vm-images: [build-nico-vm-images]
```

Save the workspace configuration as `/var/tmp/dante-image-workspace/dante.yaml`
and run:

```bash
dante execute --workspace /var/tmp/dante-image-workspace --config dante.yaml --workflow build-vm-images
```

Prepare a Linux AMD64 or ARM64 runner with a matching DANTE vm daemon,
QEMU and ARM firmware, Packer, Go, an ARM64 C compiler, Python/PyYAML,
Docker, Skopeo, and the VM recipe prerequisites. Run `pull-dsx-images` first to
extract Scout and mirror its published BMC input. These are independent tasks;
wire matching paths through their own YAML configurations.

Packer provisions these disks over forwarded SSH. TCG image builds do not require
`/dev/kvm` or `/dev/vhost-vsock`; use an isolated `vm daemon --command-only`
with a private `XDG_RUNTIME_DIR`, as the bundle publication workflow does.
`setup_daemon: true` still installs the full host service and requires the usual
KVM/vsock host prerequisites; it cannot be combined with `accelerator: tcg`.
TCG can take substantially longer than KVM. Adapted recipes allow up to 60 minutes
for guest SSH readiness and 20 minutes for shutdown under TCG. These settings do
not relax the KVM requirements for deploying a running NICo lab.

Consolidated bundle publication selects `bfb_mode: repository` and
`image_builder: native` and prepares a cached,
digest-pinned builder for each native host automatically. Native provisioning also requires
`python-hcl2==7.3.1` on the runner and privileged Docker access. Packer evaluates
the original recipe expressions; vmctl retains its input validation, parent
relationships and registry cache. Package installation and driver compilation
run in a native chroot. When its loop-device probe succeeds, the builder mounts
the original filesystems directly and preserves partition identities and file
metadata. Libguestfs handles disk inspection and bootloader updates; it also
provides a slower filesystem-transfer fallback when loop devices are unavailable.
Its small appliance can use TCG when KVM is unavailable. Required OFED/MFT drivers
remain part of the DPU image. This mode does not start a deployment or require
host vsock.

AMD64 publication builds host, fabric and BMC disks natively and restores the
matching ARM64 profile's two DPU disks by immutable digest. DPU software, Scout,
firmware installers and the CNI used inside those guests remain ARM64. The native
executor verifies the filesystem architecture before entering a chroot and never
runs ARM guest provisioning under an AMD64 executor. AMD64 runtime preparation
also consumes the verified x86 boot artifacts from the container publication.
Each profile has separate disk aliases and a host-specific runtime payload.

The consolidated publication action defaults to a separate 1440-minute
(24-hour) timeout for each build job; `timeout_minutes` accepts 1–1440 minutes.
There is no shared deadline across dependent jobs, so earlier container builds
do not consume the VM jobs' allowance. A failed or cancelled job leaves the
bundle incomplete and retains published caches for the next attempt. Actual
build duration depends on runner capacity, downloads and registry throughput.

When `image_registry.vm_images` selects all six immutable VM references for the host profile
from a compatible bundle, the adapter pulls those disks and prepares native
device/firmware packages without rerunning the disk recipes. It still exports the
host/DPU `.vmi` files and writes the prepared deployment stack.

The client owns dry-run: it validates configuration and records the plan without
creating directories or running tools. Results contain the VM state directory,
rendered stack path, exported DPU/host paths, and completion status. The task
publishes input-addressed cache artifacts only when `artifact_cache` and
`image_registry.artifact_publish` are both enabled. Use
`publish-nico-vm-images` separately for named disk destinations. Containerized
PXE/firmware packaging and deployment are separate operations.

The build also writes `deploy-vm.yaml` beside the recipe stack. It pins each native
device to its prepared package digest and removes VM image recipes, so
`deploy-nico-vms` cannot compile devices implicitly during `vm stack up`.
The `deployment_stack_path` result identifies this file. Deployment checks that
it still matches the original stack before activating the lab. Older workspaces
without this file need another explicit artifact build before deployment.

The DSX image publication action includes this task in `images-publish-all`.
See the [full build bundle](https://github.com/NVIDIA/dante/blob/main/ci/dsx-publication/README.md#full-dpf-and-vm-build-bundle)
for runner prerequisites, task order, and publication scope.

## Optional remote source preparation

| Parameter | Default | Description |
|---|---|---|
| `local` | `true` | Preserve runner-local builds. Set `false` to use global SSH configuration; all configured paths then refer to that target, which must use the selected Linux host architecture. No fallback to local execution occurs. |
| `build_support_images` | `false` | Before building disks, build/publish missing BMC, stock CNI and PXE builder container inputs using existing package clients and `image_registry`. The default retains the published-input-only behavior. |

```yaml
tasks:
  build-nico-vm-images:
    local: false
    build_support_images: true
    working_directory: /home/lab/nico/vm
    source_path: /home/lab/nico/infra-controller
    vm_binary_path: /home/lab/nico/vm/bin/vm
    scout_binary_path: /home/lab/nico/infra-controller/target-arm64-local/aarch64-unknown-linux-gnu/release/forge-scout
    registry: nvcr.io/0494871591892252/devtech-core
    image_tag: 956544eb66ab86b60df9452d9ec649a711f82304
    image_registry:
      repository: nvcr.io/0494871591892252/devtech-core
    setup_daemon: false
    rebuild: false
```

Run NICo source/DPF service builds and `install-nico-vm-prereqs` first. The latter
owns VM host package installation and daemon setup. SSH, usable Docker/Buildx
and source-repository credentials must already work. Dry-run validates inputs
and records the plan without connecting or creating artifacts.

## Optional HTTP registry lookup

| Parameter | Default | Description |
| --- | --- | --- |
| `registry_insecure` | `false` | Permit HTTP manifest lookup only for the host in `image_registry.repository`. Docker daemon trust must already allow that registry; other hosts retain normal TLS behavior. |

For an explicitly selected local registry, add the following to this task configuration:

```yaml
registry_insecure: true
image_registry:
  repository: lab-host:5000/nico
```
