<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# NICo VM Client

## Overview

The `nico_vm` package is the internal, dry-run-aware client used by the four
NICo managed-host VM tasks. Task code delegates host mutation to this client;
the client sends bounded scripts and source archives through DANTE's SSH
client. No task invokes a third-party CLI directly.

The client owns lifecycle operations plus one-shot Machine-flow phases:

| Operation | Behavior |
| --- | --- |
| `Install` | Installs x86 and ARM VM/PXE build dependencies, stages or builds a workspace-local `vm` executable, applies exact-path host policy, enables owned user lingering, installs the per-user daemon, and runs `vm doctor`, including a real rootless user/network namespace policy probe. |
| `Deploy` | Verifies the installed per-user daemon, stages content-addressed source assets and bundled DPU tools, resolves artifact inputs, reuses matching VM, device, helper and container artifacts from local caches or the configured registry, and builds confirmed misses. It starts a bootstrap topology, exports `M+2` networks, snapshots and reconciles the test-only NICo site settings, disables Site Explorer Machine creation, attaches NICo, publishes the live `site-root` certificate through NICo PXE, and only then starts the directly injected DPUs and their BMCs from the complete `4M`-VM manifest. |
| `WaitForDPUDiscovery` | Waits only for selected DPU guests to obtain their DHCP-created NICo Machine-interface IDs, returning no certificate material. |
| `Verify` | Checks complete VM, network, Multus, BMC, PXE, and NICo readiness after the task has made any required direct Forge discovery calls, including NICo-issued agent certificates for the first `N` groups. |
| `Destroy` | Checks the installed daemon, restores captured NICo resources, withdraws networks, and destroys every resource owned by the VM stack, including older manifest orphans. Even when daemon or stack cleanup fails, it continues by removing the daemon, restoring DANTE-owned lingering, and performing any requested workspace removal. The workspace and its VM image cache are retained by default. |
| `Uninstall` | Safely removes any remaining per-user daemon and current or legacy DANTE-owned affinity artifacts, restores DANTE-owned lingering, then removes the task-specific apt package set, DANTE-owned host policy, and HashiCorp apt configuration. It removes the validated working directory only when requested. Shared host packages retained by policy are left installed. |
| `RearmDPUs` | Recreates selected blank DPU guests at the PXE boundary without performing discovery sleeps. It supplies every image required by the selected DPU definitions, accepts generated manifests regardless of YAML indentation, and fails if any requested DPU definition is absent. |
| `RearmHosts` | Configures the admin fabric and one-shot host PXE override. Restarts selected hosts unless their numbers are in `PreservePowerHostNumbers`, which leaves power cycling to NICo without skipping network or boot preparation. |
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
VM images remain under `<working_directory>/state`. Deploy asks vmctl to
resolve each image's current build inputs before building. The key includes
the recipe, declared external scripts and firmware, Packer arguments and
binary contents, and any parent image identity. Destroy and uninstall preserve
this directory unless `remove_vm_dir` is explicitly enabled.

### Reusable VM artifacts

The workflow's `image_registry.repository` also selects the namespace for
vmctl images, native device packages, native QEMU and DPF helper
executables. DANTE writes
the corresponding `artifact-registry` and `artifact-publish` settings into
`<working_directory>/state/.vm.cfg`, preserving other project settings.

| Parameter | Default | Behavior |
| --- | --- | --- |
| `image_registry.repository` | Empty | Shared registry namespace for immutable VM artifacts; an empty base namespace keeps builds local. Per-container image overrides do not select a VM artifact namespace. |
| `image_registry.artifact_publish` | `false` | Enables publishing missing VM artifacts after successful builds and publishing verified local entries. The global value is inherited unless a task explicitly overrides it, including `false`. Without publication, builds can consume the shared cache and build missing artifacts locally. |

For example, enable publication to the selected NGC team:

```yaml
global:
  image_registry:
    repository: nvcr.io/0494871591892252/devtech-core
    artifact_publish: true
```

Verified cache hits skip compilation or Packer when their complete input keys
match. Host architecture, toolchain and other build inputs can select different
artifacts; native QEMU keys also include the installation root and host package
inventory. Input resolution and validation still run on a cache hit. A confirmed
missing artifact allows a build; authentication, transport and verification
failures stop the operation. DPF helpers use separate content-verified local entries and remote
packages for the selected target architecture and effective toolchain. Linux
ARM64 hosts use their own native QEMU/device artifacts; AMD64 host artifacts
require separate builds. ARM64 DPU helpers remain ARM64 when their managed
hosts use AMD64, and pure Go helpers can be cross-compiled.

DPF installation completion is tied to the current accepted media request.
The BMC retains verified installed-disk boot completion across proxy restarts
and the DPU agent's system reset, and clears it when another request is
accepted. The installed guest waits for that durable acknowledgment before
starting `dpu-agent`; an unavailable or mismatched acknowledgment prevents the
agent from starting. Rebuild the affected helper, DPU/BFB and PXE artifacts and
recreate the DPF workspace to adopt this change. Updating the source does not
modify an already running installation.

Copied Ubuntu root recipes declare their `ubuntu_image_checksum` values as
`vm_cache_remote_inputs`. Before looking up either cache, vmctl hashes the
current public HTTPS checksum document, so an upstream image update changes
the build key even when its URL stays the same. Each document is limited to
1 MiB and a 30-second fetch; fetch failures stop the lookup. Fixed checksums
and explicit `file:` checksum inputs also work. An HTTPS checksum recipe still
needs access to that document on a cache hit. After Packer finishes, vmctl
rechecks the declared inputs and rejects publication if a source file or
checksum document changed during the build.

The effective `image_registry.repository` selects the VM artifact namespace.
A task with an empty repository inherits the global value; an empty effective
namespace keeps vmctl builds local. With a namespace configured, vmctl looks up
the matching artifact before building. There is no universal pull-only or
build-only switch, and `artifact_publish: false` controls vmctl publication,
not container image publication.

Omitting `NGC_CLI_API_KEY` does not disable registry lookup: existing registry
authentication may be used. Missing or invalid credentials that cause a registry
request to fail do not trigger a source build.

Family paths and tags are computed from the artifact type and resolved inputs.
Published tags use `vmctl-<family>:inputs-<sha256>` and refuse replacement with
different content. Per-container path/tag overrides do not select a VM, device
or helper artifact version. No automatic registry garbage collection runs during a
build, destroy or uninstall. Registry retention is managed separately from
local caches. `vm image prune` removes unreferenced local image versions; it
does not remove published artifacts. Removing the workspace clears its local
state, while host-managed native QEMU installations have a separate lifecycle.

Boot firmware continues to use its existing explicit OCI references and local
package cache. Those imports share registry credentials, and firmware files
declared in image recipes affect the image build key. This setting does not
add an automatic firmware build/publication cache.

Standalone DPF static PXE production (`include_dpf_pxe: true`) also needs a
host-compatible `vm` executable with the `artifacts` commands to cache its
helpers. The Dante container includes this executable. A source-built publisher
launched by image Actions builds the matching host executable automatically.
Other source-built publisher invocations can use these environment settings:

| Environment setting | Default | Behavior |
| --- | --- | --- |
| `VM_BIN` | Bundled `vm` path | Explicit executable for helper cache operations; must run on the Linux publication host. |
| `DANTE_NICO_VM_TOOLS_DIR` | `/dante/src/nico-vm-tools` | Bundle root used when `VM_BIN` is empty; selects `linux-<host architecture>/vm`. |

The default image Actions workspace leaves `include_dpf_pxe: false`, so it
builds only the DPF PXE builder container. The host executable is also available
when a selected publication workspace enables full DPF static PXE production.

Published VM roots remove their builder's SSH authorization before shutdown.
Each instance installs its own `VM_SSH_AUTHORIZED_KEY` at first boot. Device
filesystems, firmware configuration, VM identities, keys and deployment state
remain local. Legacy DPU PXE inputs are materialized from a verified flattened
vmctl export, so a registry hit does not depend on old Packer output paths.
PXE cache lookup verifies each flattened `vm.image/v2` QCOW2 export and hashes
its complete disk contents, manifest and archive metadata. Only the local
source creation timestamp is excluded because a fresh registry restore assigns
a new timestamp. Source name and version, build inputs, hardware and disk
digests remain part of the key; corrupt or unsupported exports fail before
cache lookup.

The runtime is intentionally single-instance per SSH user and host. The
workspace-local executable owns `vm-daemon.service`, including the native BMC
power and one-shot PXE broker. `bmc-mock` uses its libvirt backend with the
strict `power-target` adapter; arbitrary guest-selected libvirt commands or
domains are rejected. Install owns daemon setup; deploy only validates the
running service. VM stack names, host bridges, the local registry endpoint,
and NICo Kubernetes resources use fixed names.

The services router imports both NICo's INTERNAL (`4266030000:50200`) and
EXTERNAL (`4266030000:50500`) tenant export targets. This provides the return
route for PXE and other site services while a host is still on its tenant
network, including the discovery-image boot during instance deletion.

The BMC build applies `vmctl-bmc-runtime.patch` so asynchronous VM power
changes are observed through the actual backend every second. Failed or
unrecognized reads expose an unknown power state, never a fabricated `Off`.
The machine-a-tron adapter reports an error for unknown power. Successful
vmctl resets consume one-shot boot overrides and restore persistent selection;
ordinary libvirt restart behavior is unchanged. HPE reset-completion entries
are emitted after the backend command succeeds, not when the request is
accepted. Command success does not itself prove guest OS readiness.

The same implementation serves the DPF and non-DPF stacks. It also exposes
DPU `ConfigCd` media and the `VM.BootOnce` action: the backend serializes media
changes with power operations, checks the exact inserted read-only media
identity, and avoids replaying a started boot attempt. The shared VM recipe
supports x86_64 and aarch64; the stack selects the Redfish port and firmware
versions through environment values.

### Shared BMC source

Both profiles use `assets/nico-local/build-bmc-mock.sh`, one pinned source,
and one `vmctl-bmc-runtime.patch`. The default repository is
`https://github.com/dsx-ai-factory/infra-controller.git`, commit
`921fe91f7826bb0947e47c9fda74578c26639e32`. The BMC source is independent of
the NICo control-plane source. Overrides must accept the shared patch exactly
(forward or already applied); incompatible revisions fail before publishing.

Configure `deploy-nico.deploy-nico-vms.bmc` for the non-DPF stack, or
`deploy-nico.prepare-nico-dpf.bmc` for DPF. DPF deployment consumes the
already prepared BMC, so its source selection belongs to preparation.

| Parameter | Default | Behavior |
| --- | --- | --- |
| `bmc.source_path` | Empty | Existing absolute source directory on the VM host. Without `revision`, copies its working files, including local edits, into an isolated build directory. Excludes `repository`. |
| `bmc.repository` | Shared repository above | Override source repository; requires a full `revision`. |
| `bmc.revision` | Shared commit above when no source path is set | Full lowercase 40-character commit. With `source_path`, archives that exact local commit; otherwise fetches it into the isolated build directory. Mutable branch names and short hashes are rejected. |

For example, pin the DPF simulator independently of NICo:

```yaml
tasks:
  deploy-nico:
    prepare-nico-dpf:
      bmc:
        revision: "921fe91f7826bb0947e47c9fda74578c26639e32"
```

To build local simulator changes in the non-DPF profile:

```yaml
tasks:
  deploy-nico:
    deploy-nico-vms:
      dpf:
        enabled: false
      bmc:
        source_path: /opt/infra-controller-bmc
```

The builder never patches the original checkout. It labels the image with the
selected revision (`local-source` for uncommitted working files) and patch
SHA-256. An explicit `bmc_image` skips building and cannot be combined with
source overrides. These settings select builds for a fresh deployment; they
do not roll a new simulator into running BMC containers. Recreate the owned
lab for changed source inputs, or use the explicit image-upgrade helper below.

`upgrade-bmc-image.sh` can deploy a digest-pinned artifact to explicitly
selected BMC service containers without restarting their host or DPU VMs. It
pre-pulls the artifact, atomically updates the BMC image in the existing guest
defaults file, and verifies the running container and Redfish listener. Active
boot overrides or non-default boot orders block the rollout. The helper checks
host and DPU boot identities, pending boot requests and media before and after,
and emits the evidence as JSON. An entirely absent override in the fresh BMC
profile is equivalent to `Disabled`; null, partial or unknown overrides are
rejected. Failed rollouts retain their raw and effective boot snapshots and
available VM snapshots in the directory printed with the error. An explicit host-only
`NICO_LOCAL_ALLOW_HOST_NETWORK_REARM=true` permits only the profile's expected
pending network-boot change from false to true; the caller must first verify
that the selected QA host is Ready and unallocated. This setting does not
permit a VM restart or a DPU boot change.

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
