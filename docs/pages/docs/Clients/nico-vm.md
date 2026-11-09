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
| `Install` | Installs x86 and ARM VM/PXE build dependencies (including Clang and LLD for the RShim EFI loader that VM image builds compile) and builds the `vm` runtime's pinned `passt` release at the path `vm doctor` requires (reusing an installed executable), stages or builds a workspace-local `vm` executable, applies exact-path host policy (requesting `vm`'s managed Go toolchain for native device builds with `--device-builds` when the runtime supports it), enables owned user lingering, installs the per-user daemon (on a host whose system QEMU for a guest architecture is older than 8.0, such as Ubuntu 22.04's 6.2, a DANTE-managed `vm-daemon.service` drop-in points `VM_QEMU_SYSTEM_AARCH64`/`VM_QEMU_SYSTEM_X86_64` at `vm`'s native QEMU, which managed `passt` egress requires; on such a host every guest of that architecture then runs on `vm`'s QEMU, and the daemon must show the override after setup. When no QEMU 8.0 or newer is available for that architecture and the runtime offers `vm host setup --native-devices`, `Install` fails before any guest starts), and runs `vm doctor`, including a real rootless user/network namespace policy probe. |
| `Deploy` | Verifies the installed per-user daemon, stages content-addressed source assets and bundled DPU tools, rebuilds source-derived ARM64 and container artifacts, and reuses input-matched VM images or builds missing/stale images. It starts a bootstrap topology, exports `M+2` networks, snapshots and reconciles the test-only NICo site settings, disables Site Explorer Machine creation, attaches NICo, publishes the live `site-root` certificate through NICo PXE, and only then starts the directly injected DPUs and their BMCs from the complete `4M`-VM manifest. |
| `WaitForDPUDiscovery` | Waits only for selected DPU guests to obtain their DHCP-created NICo Machine-interface IDs, returning no certificate material. |
| `Verify` | Checks complete VM, network, Multus, BMC, PXE, and NICo readiness after the task has made any required direct Forge discovery calls, including NICo-issued agent certificates for the first `N` groups. |
| `Destroy` | Checks the installed daemon, restores captured NICo resources, withdraws networks, and destroys every resource owned by the VM stack, including older manifest orphans. Even when daemon or stack cleanup fails, it continues by removing the daemon, restoring DANTE-owned lingering, and performing any requested workspace removal. The workspace and its VM image cache are retained by default. |
| `Uninstall` | Safely removes any remaining per-user daemon, the DANTE-owned native QEMU drop-in, and current or legacy DANTE-owned affinity artifacts, restores DANTE-owned lingering, then removes the task-specific apt package set, DANTE-owned host policy, and HashiCorp apt configuration. It removes the validated working directory only when requested. Shared host packages retained by policy are left installed. Like `vm`'s native QEMU, the pinned `passt` build under `/usr/local/lib/vm/passt` and `vm`'s managed Go toolchain under `/usr/local/lib/vm/go` stay installed; a later `Install` reuses them. |
| `RearmDPUs` | Recreates selected blank DPU guests at the PXE boundary without performing discovery sleeps. It supplies every image required by the selected DPU definitions, accepts generated manifests regardless of YAML indentation, and fails if any requested DPU definition is absent. |
| `RearmHosts` | Configures the admin fabric and one-shot host PXE override. Restarts selected hosts unless their numbers are in `PreservePowerHostNumbers`, which leaves power cycling to NICo without skipping network or boot preparation. |
| `ObserveDPUAgent` | Performs one immediate DPU service, admin-network, active-root certificate-chain, and agent-produced DHCP configuration observation. |
| `ObserveHostBoot` | Performs one immediate host readiness-marker and Linux boot-ID observation. |

The modeled-DPF ToR uses 32 of vmctl's 33 managed NIC slots: 30 DPU-facing
ports (15 pairs), one fabric uplink, and one admin attachment for the Launch
Layer services gateway. The unused DPU-16 port pair is omitted, leaving one
spare slot. All six uplinks for the three modeled DPUs remain connected.
The guest boot configuration and native topology verifier use the same port
selection. Rebuild the fabric image and recreate the prepared VM workspace
to adopt this topology; existing VM disks and running machines are unchanged.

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

The DPF profile retains its vmctl
`c2fc9c4b8f82b8eba4d5d2fc2d042a2c92e82a8c` source baseline with native direct uplinks,
stock HBN 3.4.0, the v1 DOCA flavor and unchanged vendor OVS CNI. Its DPU-agent
container uses official MFT. The VM runtime, embedded native devices and their
SDK dependencies were refreshed together to
`942b5e663d9559ff15d722cce1fbdae8a7a054c5`; native device packages rebuild from
these embedded inputs. The legacy non-DPF profile retains its bundled
hardware helpers. See [DPF preparation](../Tasks/deploy-nico.md#prepare-nico-dpf)
for the topology and migration requirements.

DPF installation verification follows the selected BFB mode. Repository images
must contain the firmware-media helper's receipt at
`/var/lib/nico-local/dpf-firmware-media.sha256`. Stock RShim installations instead
require the BMC installation journal, the pinned vendor BFB SHA-256, a working
RShim serial console, and matching serial/SSH boot identities on the running
Ubuntu 24.04 guest with 64 KiB pages. These installation checks run before
external FMDS verification; a receipt is never created to satisfy the stock path.

Stock-BFB boot diagnostics are opt-in. Set
`tasks.deploy-nico.prepare-nico-dpf.dpf.dpu_boot_diagnostics: true` in the
workspace YAML. The orchestrator passes this selection to its image build;
standalone `build-nico-vm-images` callers must use the same
`dpu_boot_diagnostics` value. The default is `false`. Deployment rejects a
selection that differs from the prepared artifact configuration. The option
requires ARM64 stock-RShim mode and applies to fresh DPU provisioning.

When enabled, flavor preparation and managed-key authorization add `rd.debug`,
`rd.udev.log_level=debug`, `systemd.log_level=debug`,
`systemd.log_target=console`, `log_buf_len=16M`,
`rd.systemd.debug_shell=ttyAMA0`, and
`rd.systemd.mask=dracut-cmdline-ask.service`. The debug shell provides
unauthenticated root access through the paired BMC's RShim serial console.
The optional dracut command-line prompt is masked to prevent serial-terminal
contention. Boot proceeds without an `rd.break` breakpoint.
The post-install hook rebuilds the installed initramfs with block-event
monitoring, libblkid debug logging, and udev syscall tracing before coldplug.
Output is volatile: `/run/udev-block-events.log` and the root-only
`/run/dante-udev-debug/` directory. Capture services stop at switch-root.
Tracing changes boot timing; disabling the flag omits these diagnostic
additions and the diagnostic initramfs rebuild.

### Reusable VM artifacts

The workflow's `image_registry.repository` also selects the namespace for
vmctl images, native device packages, native QEMU and DPF helper
executables. DANTE writes
the corresponding `artifact-registry`, `artifact-publish`, and `artifact-tag` settings into
`<working_directory>/state/.vm.cfg`, preserving other project settings.

| Parameter | Default | Behavior |
| --- | --- | --- |
| `image_registry.repository` | Empty | Shared registry namespace for immutable VM artifacts; an empty base namespace keeps builds local. Per-container image overrides do not select a VM artifact namespace. |
| `image_registry.artifact_publish` | `false` | Enables publishing missing VM artifacts after successful builds and publishing verified local entries. The global value is inherited unless a task explicitly overrides it, including `false`. Without publication, builds can consume the shared cache and build missing artifacts locally. |
| `image_registry.artifact_tag` | Empty | Bundle tag appended to each VM artifact's exact build-input tag. Inherits the global value; supports periods and the publisher's long-tag encoding. Requires a repository and `artifact_publish: false`. Empty selects the canonical input-addressed cache. |
| `image_registry.vm_images` | Empty | Complete catalog mapped to immutable OCI `repository@sha256:digest` references. ARM64 stock-RShim requires `host-blank`, `host-os`, `dpu-target`, `fabric`, and `bmc-arm64`. Repository mode additionally requires `dpu-os` and uses the host architecture's `bmc-arm64` or `bmc-amd64`. The selection must match `prepare-nico-dpf.dpf.bfb_mode`; incomplete, unpinned, or mismatched catalogs are rejected. Stock restore also verifies the BMC's RShim input hashes. |

For example, enable publication to the selected NGC team:

```yaml
global:
  image_registry:
    repository: nvcr.io/0494871591892252/devtech-core
    artifact_publish: true
```

Verified cache hits skip compilation or Packer. A confirmed missing artifact
allows a build; authentication, transport and verification failures stop the
operation. DPF helpers use separate content-verified local entries and remote
packages for the selected target architecture and effective toolchain. Linux
ARM64 hosts use their own native QEMU/device artifacts; AMD64 host artifacts
require separate builds. ARM64 DPU helpers remain ARM64 when their managed
hosts use AMD64, and pure Go helpers can be cross-compiled.

Standalone `BuildVMImages` also accepts `image_builder: native` with an immutable
`native_builder_image`. The publication workflow selects this backend on shared
ARM64 runners so package installation and DKMS compilation use the runner CPU.
The builder image digest, adapter sources, original recipe inputs and parents
all affect the cache identity. Native provisioning preserves the same six-disk
publication contract; it does not change the accelerator used to deploy the VMs.

For a published bundle, follow the shared `use-ngc-bundle` skill. Its manifest
resolves the full image tags and chart versions, and the configurator sets
`artifact_tag` for compatible runtimes. For example, `bundle-1.0.3` selects VM
cache aliases ending in `-bundle-1.0.3` while retaining the required input hash.
The CLI downloader can also select the published `vm` executable through
`local_vm_binary_path` and `vm_binary_sha256`. Choose the target Linux host's
architecture and make that path available to the Dante controller.
Older bundle runtimes use their canonical VM cache with an explicit notice.
Host package/toolchain differences still cause cache misses, particularly for
native QEMU; deployment-specific provisioned disks and PXE media remain builds.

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

Published tags use `vmctl-<family>:inputs-<sha256>` and refuse replacement with
different content. No automatic registry garbage collection runs during a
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
Each instance installs its own `VM_SSH_AUTHORIZED_KEY` at first boot. The
nico-local node and BMC hooks also run on later boots: an instance's first boot
replaces any keys on the disk with that key, and later boots keep keys added
since and add the key only if it is missing. Device
filesystems, firmware configuration, VM identities, keys and deployment state
remain local. Legacy DPU PXE inputs are materialized from a verified flattened
vmctl export, so a registry hit does not depend on old Packer output paths.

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

The BMC image runs `vm-bmc-mock`: upstream `bmc-mock` used as a library, with
a small VM adapter crate built as a member of the pinned infra-controller
workspace. Upstream observes asynchronous VM power changes through the backend,
reports unknown power instead of a fabricated `Off`, records HPE reset-completion
entries only after the backend command succeeds, and loads durable account
state with `--state-file`. The adapter sets upstream's
`restart_loads_persistent_definition`, so successful vmctl resets consume
one-shot boot overrides and restore persistent selection. Command success does
not itself prove guest OS readiness.

Host BMCs emulate a Dell PowerEdge R750 (`dell_poweredge_r750`), the profile
NICo drives with standard Redfish: `ForceRestart` for restarts, no event-log
restart verification, and the standard forced factory-password change. The
image sets this default in `/etc/vm/nico-local-defaults`; a VM can override it
with `BMC_HARDWARE_PROFILE` in its environment, for example
`hpe_proliant_dl380a_gen11`. Helper scripts read the host system ID from the
BMC's `Systems` collection instead of assuming a vendor's ID. The host guests
keep their own SMBIOS vendor.

The same image serves the DPF and non-DPF stacks. Upstream exposes DPU
`ConfigCd` media; the adapter adds the VM's media identity (`Oem.VM.MediaId`)
and the `VM.BootOnce` action, holding upstream's virtual-media drive lock while
it checks the exact inserted read-only medium, and does not replay a started
boot attempt. Upstream bmc-mock is used unpatched. An HPE BMC serves
`GracefulRestart` as a graceful restart, as current iLO firmware does. NICo
sends `GracefulRestart` to HPE BMCs when it wants a hard restart, so a lab that
selects the HPE profile should set `BMC_HPE_ILO5_LEGACY_GRACEFUL_RESTART=true`.
`run-bmc.sh` then passes the adapter's `--hpe-ilo5-legacy-graceful-restart`
option, and the BMC serves `GracefulRestart` as a `ForceRestart`, as iLO 5
firmware before v2.90 did. The option has no effect on other vendors' BMCs. The
shared VM recipe supports x86_64 and aarch64; the stack selects the Redfish port
and firmware versions through environment values.

### Shared BMC source

Both profiles use `assets/nico-local/build-bmc-mock.sh` and one pinned
source. The default repository is
`https://github.com/dsx-ai-factory/infra-controller.git`, commit
`25655bd505236315190b5019dae3f826048e2042`. The BMC source is independent of
the NICo control-plane source. The build copies the source into an isolated
workspace, adds the adapter from
`bmc-mock/adapter` as `crates/vm-bmc-mock` with its `Cargo.lock.patch`, and
builds `bmc-mock/Containerfile`. Every step applies exactly; an incompatible
source revision fails before anything is built or published. For builds behind
mirrors, `NICO_BMC_RUST_IMAGE`, `NICO_BMC_RUNTIME_IMAGE`,
`NICO_BMC_DEBIAN_MIRROR` and `NICO_BMC_CARGO_REGISTRY` are passed to the
Containerfile when set.

Default BMC container cache tags include a hash of the selected source
repository and commit, the adapter inputs (every file under `bmc-mock/` except
`source.env`), and the build recipe. Changing any of them
selects a new cache entry without overwriting older bundles. Publication and
VM preparation verify the selected image's source-revision label and its
adapter-input digest label (`io.dante.bmc.runtime-patch.sha256`, which keeps its
earlier name) before reuse. Explicit registry tag overrides keep their exact references and
must match the selected inputs. Missing canonical images are built from the
pinned source; mismatched existing images are rejected.

The shared BMC launcher stores rotated Redfish account credentials in
`/var/lib/vm-bmc-mock/accounts.json` on each BMC guest, outside the disposable
container. Credentials survive container replacement and guest reboot. The
state directory is mode 0700 and account files are written atomically with
mode 0600. Invalid saved state prevents startup instead of restoring factory
credentials. Destroying the BMC guest also removes its account state. The launcher also
mounts the named Podman volume `vm-bmc-virsh-media` at `/var/lib/vm-bmc-virsh`,
where the `vm-bmc-virsh` adapter records which virtual medium backs each
virtual CD, so that record also survives container replacement.
Rebuild both the simulator container and BMC VM image to adopt this behavior.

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
        revision: "25655bd505236315190b5019dae3f826048e2042"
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

Remote lifecycle operations flow through the SSH client in dry-run mode. Scripts and
archives are represented by byte counts and SHA-256 digests in the action log;
binary or secret content is not recorded. A nil SSH client is valid only in
dry-run mode.

## Safety boundaries

Working directories must be absolute, narrow remote paths with at least three
components. This protects the recursive uninstall and content-addressed asset
replacement operations from broad targets. The `vm` executable is always
scoped to `<working_directory>/bin/vm`.

## Image build tasks

`BuildVMImages` runs the embedded ARM64 VM recipes on the selected Linux ARM64
build host using published BMC and Scout inputs. `NewLocalClient` and the
package-level function preserve runner-local builds; `NewClient` executes on
its SSH target with target-local paths. The task selects SSH with `local: false`.
Optional `build_support_images: true` prepares missing BMC, CNI and PXE builder
inputs first. The client owns the build workspace and uses the configured vm
executable without deploying Kubernetes or starting the lab.
`PublishVMImages` independently publishes existing disks to explicit OCI
references and refuses to replace different content at an existing tag.
Both operations validate their configuration and record planned actions before
any filesystem or process access in dry-run mode.

See [build-nico-vm-images](../Tasks/build-nico-vm-images.md) and
[publish-nico-vm-images](../Tasks/publish-nico-vm-images.md) for all parameters
and executable workspace examples. Use
[pull-dsx-images](../Tasks/pull-dsx-images.md) to fetch published containers and
extract the Scout input before building.

### Prepared VM runtime artifacts

After a completed modeled-DPU teardown, preparation verifies the retained runtime artifact receipt and clears the previous deployment records before attaching to a fresh cluster. It preserves build artifacts and refuses reactivation if host attachment cleanup is incomplete, artifacts have changed, or deployment-state paths are symlinks. This supports cold provisioning without rebuilding VM images.

`BuildVMRuntime` consumes the owned workspace from `BuildVMImages`. It builds
host proxies and installer media without rebuilding disks or changing Kubernetes.
Its client implements dry-run before authentication, staging, or tool execution.
It uses the same local/SSH selection as `BuildVMImages`; authentication, archive
staging, packaging and optional bundle publication all execute on that host.
A failed SSH connection never falls back to runner-local execution.
It requires a published PXE builder and keeps cache publication disabled.

The runtime receipt covers the native deployment stack, helpers, boot media,
CNI references, and image metadata. `prepare-nico-dpf` checks that receipt and
binds deployment kubeconfig paths without changing the recorded build inputs.

`ConfigureExistingRuntime` applies VM host policy to an existing workspace
executable and checks its running daemon. Unlike `Install`, it does not install
packages, replace binaries, build native QEMU, or restart machines. It requires
`KillMode=process` and restarts the daemon so the new AppArmor executable
attachment takes effect while detached VM processes remain running. The
`install-nico-vm-prereqs` stage selects it with `mode: existing`; it requires
passwordless sudo and the daemon to be running under the SSH user.

When modeled DPUs are already enrolled, VM deployment verifies the existing
stack without reapplying the original blank disks or boot state. NICo and DPF
retain ownership of installation and power transitions. Resume only after
their power cycle has completed; the final VM health check requires running
guests.

VM deployment also reconciles PXE DNS against the routed HTTP service VIP.
Scout uses the routed API service on port 443 through a certificate-covered
hostname, preserving the vmctl demo's `https://carbide-api.forge.` endpoint.
The launch manifest corrects the legacy `:1079` override in previously prepared
bundles without modifying artifact receipts or rebuilding images. Existing
guests retain their injected configuration until recreated.
DPU agents retain their OOB API endpoint.
Guest DNS refresh allows three attempts per DPU, with a 90-second timeout
per attempt and a 10-second delay between attempts. Each attempt rechecks the
resolver first; an already-correct resolver requires no change. Exhausted
retries fail the workflow.
When these records change, it rolls the modeled DPU agent DaemonSets to refresh
their startup DNS cache. Repeating the same configuration does not roll them
again. NICo retains responsibility for retrying host discovery.

For development labs, `deploy-nico-vms.dpf.discovery_retry_seconds` can shorten
NICo’s controller retry interval (for example, `900` for 15 minutes). The default
`0` preserves the existing interval. DANTE records the original configuration
for restoration and rolls the API when the selected configuration changes.

The modeled DNS service also receives a routed MetalLB VIP for tenant hosts.
DANTE configures NICo DHCP to advertise that routed resolver, renews existing
DPU OOB leases and their active per-link resolver, and refreshes agent startup DNS. This keeps tenant DNS off the
OOB-only addresses without rebuilding the DPU OS.

`ObserveDPF` stages the current embedded observer, checks DPU services, and
reconciles the modeled ToR routes. If the imported ToR reports FRR's stale
running-datastore lock, it stops the gateway timer, restarts FRR once, retries
the gateway update, and restores the timer. Other failures are returned.
`VerifyDPFStack` checks the complete running stack after host onboarding reaches
Ready, because Core may deliberately power down guests during onboarding.
Both operations validate runtime ownership and support dry-run without SSH.

The DPF adapter reloads DHCP when its ConfigMap revision changes and refreshes
DPU agent resolver snapshots after guest reboots. Machine-flow observation repeats
DNS reconciliation after the DPU nodes become ready, including on fresh deployments.

During first attachment, `deploy-nico-vms` reconciles PXE volumes before
checking the BFB and bootloader URLs and before starting NICo discovery.
It refreshes this deployment adapter from the current DANTE assets when reusing
a prepared workspace; VM images are not rebuilt.

The PXE adapter mounts the chart artifact volume into the VM artifact init
container and both HTTP servers. Helm-provided validation artifacts and the
simulator boot files therefore remain visible together after a Helm upgrade.

If DPF replaces an agent pod during the FMDS metrics check, observation waits
for readiness and rediscovers the endpoints once. Both attempts require a fresh
success-counter increase; persistent scrape failures still fail the workflow.
