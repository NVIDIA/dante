<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Deploy NICo Task

## Overview

`deploy-nico` deploys a complete NVIDIA Infrastructure Controller (NICo) lab
on the configured SSH host with a single task. It checks out and builds the
unified `infra-controller` source, starts a registry and a Kubernetes cluster,
generates lab configuration, installs the NICo prerequisites and Helm
releases, and optionally runs the DPF, simulator-site,
managed-host VM, and hardware-validation stages. Diagnostics, validation, and
run analysis always run at the end, even when an earlier stage fails.
A DANTE-owned RMS release is not a stage: install it with the standalone
[deploy-rms](deploy-rms.md) task in a later workflow step.

The task runs a fixed, internal sequence of **stages**. Each stage corresponds
to a task that was previously registered separately (for example
`build-nico-images` or `deploy-nico-vms`). A stage is configured through a
nested block under `deploy-nico` that uses the former task name as its key, so
an existing per-task block moves under `deploy-nico:` unchanged. Stages pass
their results directly to later stages; for example, `deploy-nico-core` reads
the registry and tag from the `build-nico-images` result.

Stage selection is config-driven:

- The selection flags in the next section choose which optional stage groups
  run and which Kubernetes backend is used.
- Every stage block also accepts `skip: true`, which skips that one stage while
  the rest of the sequence still runs. When the workflow invokes `deploy-nico`
  more than once, skipped stages retain their earlier outputs for later stages
  and standalone workflow tasks.

The stage order is fixed. Individual stages cannot be run standalone or
targeted with `--resume-from`; to repeat part of a deployment, run
`deploy-nico` again with the already-completed stages skipped (most stages are
idempotent and reuse existing state). [destroy-nico](destroy-nico.md) is the
matching teardown task.

### Helm chart selection

`chart_registry` inherits [the shared chart registry configuration](publish-dsx-charts.md#shared-chart-selection).
Primary release charts are selected while `prepare-nico-lab-config` still has a
pristine worktree; generated values and local patches are applied afterwards.

| Scope | Preparation behavior |
| --- | --- |
| `prepare-nico-lab-config.chart_registry` | Base policy for pristine source charts. Unset release settings preserve its overrides. |
| `deploy-nico-core.chart_registry` | Explicit common settings select `nico`; explicit `charts` entries select their original chart names. |
| `deploy-nico-rest.chart_registry` | Explicit common settings select `nico-rest`. |
| `deploy-nico-flow.chart_registry` | Explicit common settings select `nico-flow`, independently of parent `nico`. |
| `deploy-nico-site-agent.chart_registry` | Explicit common settings select `nico-rest-site-agent`. |
| Release `chart_path` | An explicit external path uses that source chart. Known leaf roots inside the prepared tree are protected from parent hydration; custom parent or unknown internal paths require moving the chart outside the tree or disabling preparation caching. |

For example, retain Core's published chart while keeping Flow's pristine source:

```yaml
tasks:
  deploy-nico:
    prepare-nico-lab-config:
      skip: false
    deploy-nico-core:
      chart_registry:
        repository: oci://nvcr.io/0494871591892252/devtech-core
    deploy-nico-flow:
      chart_registry:
        enabled: false
```

A release selection must use `prepare-nico-lab-config.output_path` as its source.
When changing that selection, run preparation again; skipping it requires a
retained preparation result with the same chart-selection fingerprint. Existing
workflows that reuse a prepared source without explicit release overrides, and
invocations that skip or do not manage the affected releases, retain their prior
behavior. Enabling a release's cache while preparation caching is disabled is
an error; enable preparation caching and opt out unwanted charts individually.
Disabling a parent chart does not disable an independently selected nested chart.
Conflicting release selections for one chart must be consolidated under
`prepare-nico-lab-config.chart_registry`.

## Selection Flags

These top-level keys are what most operators change. All are optional.

| Parameter | Type | Default | Description |
| --- | --- | --- | --- |
| `cluster_backend` | string | `microk8s` | Kubernetes backend for the NICo control plane. `microk8s` runs `deploy-nico-microk8s`, then `export-nico-kubeconfig`. `k3s` runs `deploy-nico-k3s`, then `configure-nico-registry-trust`. Any other value fails task initialization. |
| `dpf_lifecycle.enabled` | boolean | `false` | Run `prepare-nico-dpf` before `deploy-nico-prerequisites`. When `vm_lifecycle` is also enabled, `install-nico-vm-prereqs` is moved ahead of `prepare-nico-dpf`, because DPF preparation consumes its result. |
| `simulator_site_lifecycle.enabled` | boolean | `false` | Run `build-nico-simulator-images` after `build-nico-images`, and `register-nico-simulator-site` plus `import-nico-expected-inventory` after the NICo releases. |
| `vm_lifecycle` | boolean | `true` | Run `install-nico-vm-prereqs`, `deploy-nico-vms`, and `exercise-nico-machine-flow`. Set `false` when the host cannot provide `/dev/kvm` and `/dev/vhost-vsock`; the managed-host VM fleet is then not validated. |
| `recreate_hosts` | boolean | `false` | Run `recreate-nico-hosts` after `deploy-nico-vms`. Requires `vm_lifecycle: true` (task initialization fails otherwise) and reuses the `deploy-nico-vms` block for the VM topology. |
| `hardware_validation` | boolean | `false` | Run `validate-nico-hardware` after the VM lifecycle stages. |
| `build-nico-vm-images.enabled` | boolean | `false` | Build native VM disks after VM prerequisites; requires DPF and VM lifecycles. |
| `build-nico-vm-runtime.enabled` | boolean | `false` | Build VM runtime artifacts after VM disks and before DPF preparation. |
| `deploy-rms.enabled` | boolean | `false` | Deploy RMS after cluster prerequisites and before NICo releases. |
| `deploy-stratum-sim.enabled` | boolean | `false` | Deploy StratumSIM after RMS and before NICo releases. |

The top-level `dpf_lifecycle.enabled` flag decides whether the DPF preparation
stage runs at all. It is independent of the `dpf` blocks nested inside
individual stages (`build-nico-images.dpf`, `prepare-nico-lab-config.dpf`,
`deploy-nico-prerequisites.dpf`, `deploy-nico-vms.dpf`,
`exercise-nico-machine-flow.dpf`), which control each stage's own DPF behavior
once it runs. A DPF deployment sets both; see
[`dante-nico-dpf.yaml`](https://github.com/NVIDIA/dante/blob/main/docs/examples/dsx/dante-nico-dpf.yaml).

### Task control settings

`deploy-nico` accepts the standard task control keys (`run_when`,
`max_retries`, `min_successes`, `num_executions`, and so on) described in the
[Workflow Reference](../Using%20Dante/workflow-reference.md). They apply to the
task as a whole, not to individual stages.

`exercise-nico-machine-flow` submits non-idempotent NICo mutations. When
`vm_lifecycle` is enabled and `exercise-nico-machine-flow.skip` is not `true`,
task initialization requires `max_retries: 1`, `min_successes: 1`, and
`num_executions` no greater than `1`, so the engine cannot repeat an accepted
mutation.

## Stage Execution Order

Stages run in the order below. A stage failure stops the sequence; the
always-run stages then execute and the task returns every error.

1. `checkout-nico-source`
2. `validate-nico-build-host`
3. `deploy-nico-registry`
4. `build-nico-images`
5. `build-nico-simulator-images` — only with `simulator_site_lifecycle.enabled`
6. `validate-nico-registry`
7. Cluster, selected by `cluster_backend`: `deploy-nico-microk8s` then
   `export-nico-kubeconfig` for `microk8s`, or `deploy-nico-k3s` then
   `configure-nico-registry-trust` for `k3s`
8. `prepare-nico-lab-config`
9. `configure-nico`
10. DPF preparation — only with `dpf_lifecycle.enabled`:
    `install-nico-vm-prereqs` (only when `vm_lifecycle` is also enabled),
    optionally `build-nico-vm-images` then `build-nico-vm-runtime`, and finally
    `prepare-nico-dpf`
11. `deploy-nico-prerequisites`
12. Optional services: `deploy-rms`, then `deploy-stratum-sim`, each selected
    with its own `enabled: true`
13. NICo releases: `deploy-nico-core`, `deploy-nico-rest`,
    `deploy-nico-openapi`, `deploy-nico-flow`, `deploy-nico-site-agent`
14. Simulator site — only with `simulator_site_lifecycle.enabled`:
    `register-nico-simulator-site`, then `import-nico-expected-inventory`
15. VM lifecycle — only with `vm_lifecycle`: `install-nico-vm-prereqs`
    (unless it already ran in step 10), `deploy-nico-vms`,
    `recreate-nico-hosts` (only with `recreate_hosts`), then
    `exercise-nico-machine-flow`
16. `validate-nico-hardware` — only with `hardware_validation`

Always run, in this order, after the sequence completes or fails. Each runs
regardless of the others' outcome:

1. `diagnose-nico`
2. `validate-nico`
3. `analyze-nico-run`

## Parameters

In addition to the [selection flags](#selection-flags), `deploy-nico` accepts
one nested block per stage. Every block is optional; a stage without a block
runs with the defaults below, and many empty fields are filled from earlier
stage results. Parameter names in the tables are relative to the stage block;
for example, `dpf.enabled` in the `build-nico-images` table is written as:

```yaml
tasks:
  deploy-nico:
    build-nico-images:
      dpf:
        enabled: true
```

Values marked (secret) are redacted from reports. Where an environment alias
is listed, the value can be supplied through that process environment variable
instead of the workspace file.

### Source and Build Stages

#### `checkout-nico-source`

Clones or updates the unified `infra-controller` checkout and checks out a
detached revision. Existing checkouts must be clean and have the configured
repository as `origin`. The untracked `target-arm64-local/` DPF build output is
retained so a full deployment can run again after building ARM64 services.

| Parameter | Type | Default | Description |
| --- | --- | --- | --- |
| `skip` | boolean | `false` | If true, skip the NICo source checkout |
| `repository` | string | — | Git repository containing the unified NICo source |
| `revision` | string | — | Required branch, tag, or commit to fetch and check out |
| `source_path` | string | — | Destination path for the unified NICo checkout |
| `update` | boolean | `true` | Fetch the configured revision from origin before checkout |
| `include_submodules` | boolean | `true` | Initialize and update repository submodules recursively |

#### `validate-nico-build-host`

Checks the checkout, operating system, architecture, required commands, and
free disk space before building. DANTE does not install host-owned tools. The
default command list is Git, Make, Docker, and Helmfile; the later VM stages
additionally require `docker info` and `docker buildx version` to succeed for
the SSH user. On a new Ubuntu 22.04 or 24.04 host, install Git, Make, Snap, SSH,
Docker Engine with the Buildx plugin (from Docker's official apt repository),
and Helmfile, add the SSH user to the `docker` group, and reconnect before
running the task. The filesystem containing `source_path` must meet
`minimum_disk_gb` (150 GB in the canonical workspace).

| Parameter | Type | Default | Description |
| --- | --- | --- | --- |
| `skip` | boolean | `false` | If true, skip NICo build-host validation |
| `source_path` | string | — | Path to the unified NVIDIA infra-controller checkout |
| `source_revision` | string | unset | Full lowercase 40-character NICo source commit for DPF service caching. Defaults to the checkout stage result, then a full commit in `tag`. |
| `minimum_disk_gb` | integer | `150` | Minimum free disk space required on the build filesystem |
| `require_linux` | boolean | `true` | Require a Linux build host |
| `commands` | list of string | — | Commands that must be available; defaults to git, make, docker, helm, helmfile, and python3. Image caching additionally requires skopeo. |

#### `deploy-nico-registry`

Creates or starts a persistent Docker Distribution registry on the current
host. The data volume is retained during normal cleanup.

| Parameter | Type | Default | Description |
| --- | --- | --- | --- |
| `skip` | boolean | `false` | If true, skip local NICo registry deployment |
| `name` | string | `nico-registry` | Docker container name for the registry |
| `image` | string | `registry:2` | Public OCI registry image |
| `address` | string | — | Address advertised to all Kubernetes nodes |
| `port` | integer | `5000` | Host port exposed for the registry |
| `data_volume` | string | `nico-registry-data` | Persistent Docker volume used for registry data |

#### `build-nico-images`

When shared image caching is configured, the workflow's top-level
`ngc.api_key` authenticates the image builder to NVCR automatically. Leave it
empty to use the existing NGC environment aliases or Docker authentication.
The key travels through Docker's standard input and is not part of image
references or publication reports. This also applies to the simulator, VM and
DPF image stages; custom registry hosts use their own Docker credentials.

Runs the upstream image targets and builds `crates/machine-a-tron/Dockerfile`
for the simulator image. Command output streams into the report and the
Visualizer. Before the build, DANTE configures the dedicated BuildKit builder
with the host's non-loopback DNS resolvers and runs a DNS preflight; a failing
preflight stops the stage before the long build.

- `target: images` builds native service images for the detected host
  architecture (`uname -m`, normalized to `amd64` or `arm64`).
- `target: images-arm64` builds ARM64 services and ARM machine validation on an
  ARM64 host. With DPF disabled it also builds `images-bfb-arm` and
  `boot-artifacts-aarch64`.
- `target: images-all` retains the upstream multi-architecture service,
  machine-validation, and x86 host PXE artifacts.

With `dpf.enabled`, the stage also cross-compiles and publishes the five ARM64
DPF service images (`forge-dpu-agent`, `forge-dhcp-server`, `carbide-fmds`,
`otelcol-contrib`, `transceiver-exporter`) and four OCI charts (`nico-dpu-agent`,
`nico-dhcp-server`, `nico-fmds`, `nico-otelcol`). It omits the physical
BlueField BFB artifacts; the explicit VM build tasks produce the modeled DPU firmware
instead. The builder must support ARM64 container execution, and Helm with OCI
support and binutils `strings` must be installed. Transient registry failures
during DPF builds are retried three times within `timeout_seconds`.

The shared `forge-dpu-agent` and `forge-dhcp-server` cache tags include a digest
of the full NICo source commit, ARM64 target, embedded build version, and Dante
service Dockerfile. The agent also includes the modeled firmware-query helper.
Changes to those inputs select new cache tags while the local runtime tag stays
unchanged. The build requires a matching source checkout with no tracked changes.
`source_revision` supplies the full commit explicitly; when unset, the stage uses
the preceding checkout result, or a full commit already supplied as `tag`.

The result records the source path, registry, tag, target, detected
architecture, published images (including `machine-a-tron` unless disabled),
and, with DPF, `dpf_enabled` and the `dpf_charts` references. The NICo release
stages use its registry and tag as the lowest-precedence default for
`global.image.repository` and `global.image.tag`; an explicit `values_path`
overrides them, and inline `values` override both. `prepare-nico-lab-config`
and `prepare-nico-dpf` use the DPF artifacts by default.

| Parameter | Type | Default | Description |
| --- | --- | --- | --- |
| `skip` | boolean | `false` | If true, skip NICo image builds |
| `source_path` | string | — | Path to the unified NVIDIA infra-controller checkout |
| `registry` | string | — | Destination registry namespace reachable by every cluster node |
| `tag` | string | — | Immutable image tag |
| `target` | string | `images` | Build scope: images (native services), images-all (upstream multi-architecture), or images-arm64 (ARM-only services and ARM boot artifacts; requires an ARM host) |
| `builder_name` | string | `dante-nico` | Dedicated Docker Buildx builder whose cache is owned by this NICo deployment |
| `packaging_builder_name` | string | unset | Optional existing Buildx builder for machine-validation runner/config and boot-artifact packaging only. Empty uses `builder_name`; `default` keeps these large payloads on the build host's local Docker daemon. |
| `bfb_kernel_version` | string | unset | Explicit NVIDIA 64K kernel ABI, such as `6.8.0-1064-nvidia-64k`, for the physical BFB ARM Scout and loader profiles. Requires `target: images-all` and `dpf.enabled: false`; empty preserves upstream kernel selection. |
| `registry_insecure` | boolean | `true` | Configure the dedicated builder to push to the registry over insecure HTTP |
| `include_machine_a_tron` | boolean | `true` | Build and publish the machine-a-tron simulator image for the detected target architecture |
| `dpf` | object | — | DPF configuration; enabled by default |
| `dpf.enabled` | boolean | `true` | Build and publish ARM64 DPF lab service images and OCI Helm charts |
| `dpf.chart_version` | string | `0.1.0` | SemVer version assigned to the four published DPF service charts |
| `dpf.build_version` | string | `v0.0.0-dante` | Version embedded in the cross-compiled NICo DPF service binaries |
| `timeout_seconds` | integer | `28800` | Maximum time allowed for the complete image build |

Set `build-nico-images.packaging_builder_name: default` when the native compiler
builder has remote workers but the generated boot artifacts are already on the
build host. Only the five machine-validation and boot-artifact packaging recipes
use this override; compiler and service builds retain their existing builder.
The packaging builder is not created or reconfigured by Dante. It must reach
the staging registry and support the requested image platforms, including
AMD64 shell commands through binfmt when packaging on ARM. Image tags, target
platforms and source revisions are unchanged.

For the physical CI source `956544eb66ab86b60df9452d9ec649a711f82304`, the
workspace generator selects `bfb_kernel_version: 6.8.0-1064-nvidia-64k` to retain
compatibility with NVIDIA driver `580.126.16`. Only the ARM Scout and loader
mkosi inputs are overridden; the source checkout is unchanged. The shared
`boot-artifacts-aarch64` cache tag becomes `<tag>-kernel-<bfb_kernel_version>`
while the upstream deployment tag remains `<tag>`. Publication and consumer
workspaces must select the same kernel. Explicit image-cache tag overrides take
precedence over the generated suffix. Native service-only and DPF profiles leave
this field empty.

#### `build-nico-simulator-images`

Runs only with `simulator_site_lifecycle.enabled`. Clones pinned Stratum and
RMS sources on the build host, builds native images (Stratum with Bazel, RMS
with its upstream Docker release target), and pushes them to `registry`. The
Stratum image is smoke-tested with `/stratumsim --version` before any image is
published. The host must provide Docker, Git, `timeout`, `awk`, `mold`, and the
Bazel version required by Stratum's `.bazelversion`; cross-compilation is not
provided. Image tags derive from the first 12 commit characters. Dry-run records
the plan without cloning, compiling, or pushing.

| Parameter | Type | Default | Description |
| --- | --- | --- | --- |
| `build_fleet_network` | boolean | `false` | Also build and publish the Python/iproute2 runtime consumed by `connect-nico-simulator-fleet` |
| `stratum_patch_path` | string | — | Optional build-host patch path applied only during the build |
| `stratum_patch_sha256` | string | — | Required SHA256 for the optional patch; included in the image tag and result |
| `git_config_path` | string | — | Optional build-host Git config for private dependency mirrors. Scoped to the build and passed to Bazel repository rules; does not change host Git defaults. |
| `bazel_cache_path` | string | — | Optional build-host Bazel cache directory |
| `skip` | boolean | `false` | Skip simulator source builds |
| `source_root` | string | — | Remote parent directory for clean stratum and nv-rms checkouts |
| `stratum_repository` | string | — | Authorized Stratum Git repository URL |
| `stratum_revision` | string | — | Full immutable Stratum commit ID |
| `rms_repository` | string | `https://github.com/NVIDIA/nv-rms.git` | RMS Git repository URL |
| `rms_revision` | string | — | Full immutable RMS commit ID |
| `registry` | string | — | Build-host Docker registry repository prefix |
| `bazel_path` | string | `bazel` | Build-host Bazel executable matching Stratum .bazelversion |
| `jobs` | integer | `4` | Concurrent compiler jobs, 1 to 64 |
| `timeout_seconds` | integer | `2700` | Deadline per source build, up to 14400 seconds |

#### `validate-nico-registry`

Probes the OCI Distribution API and optionally requires specific image
manifests. Probes bypass HTTP proxy environment variables. Failures report the
registry URL, HTTP status, and curl exit status.

| Parameter | Type | Default | Description |
| --- | --- | --- | --- |
| `skip` | boolean | `false` | If true, skip NICo registry validation |
| `endpoint` | string | — | Reachable registry host and port without a URL scheme |
| `scheme` | string | `https` | Registry URL scheme: https or http |
| `images` | list of string | — | Image repositories whose manifests must exist; an empty list only probes /v2/ |
| `tag` | string | — | Immutable image tag to verify |

### Cluster Stages

#### `deploy-nico-microk8s`

Runs when `cluster_backend: microk8s`. Installs or reuses a host-level
MicroK8s cluster: snap channel, containerd registry trust, kube-proxy mode,
kernel settings, DNS and hostpath-storage addons, and the generic Multus
secondary-networking prerequisite. It also creates the kubeconfig and the
`kubectl` and `helm` entrypoints used by the upstream NICo installers. The host
must be dedicated to this DANTE-owned cluster, Ubuntu's `snap` command must
exist, and the SSH user needs passwordless sudo or a protected sudo password.
Do not preinstall MicroK8s on a new target. MicroK8s restarts only when
registry trust or kube-proxy arguments change.

| Parameter | Type | Default | Description |
| --- | --- | --- | --- |
| `skip` | boolean | `false` | If true, skip MicroK8s startup |
| `sudo_password` | string | — | Optional sudo password for the MicroK8s host; defaults to ssh.password (secret) Environment alias: `NICO_SUDO_PASSWORD`. |
| `install_if_missing` | boolean | `false` | Install MicroK8s from the configured snap channel when absent |
| `channel` | string | `1.32/stable` | MicroK8s snap channel to install or refresh |
| `restart_existing` | boolean | `false` | Restart an already-running MicroK8s installation before validation |
| `bridge_netfilter` | boolean | `true` | Enable and persist Kubernetes bridge netfilter and IPv4 forwarding on the host |
| `proxy_mode` | string | `iptables` | Kube-proxy mode written to the MicroK8s service arguments |
| `enable_dns` | boolean | `true` | Enable the MicroK8s DNS addon |
| `enable_hostpath_storage` | boolean | `true` | Enable the MicroK8s hostpath storage addon |
| `ensure_schedulable` | boolean | `true` | Remove control-plane NoSchedule taints so a single-node NICo lab can run workloads |
| `insecure_registries` | list of string | — | Explicit HTTP registries trusted by MicroK8s containerd |
| `kubeconfig_path` | string | `~/.kube/config` | Remote kubeconfig path used by NICo kubectl and Helm commands |
| `wait_timeout_seconds` | integer | `600` | Maximum time to wait for MicroK8s and its node |

#### `export-nico-kubeconfig`

Runs when `cluster_backend: microk8s`. Captures the MicroK8s administrator
kubeconfig and writes a Lens-compatible copy with `0600` permissions under
`reports/<run-id>/` on the DANTE operator host. Kubeconfig content is never
streamed into logs. The file contains administrator credentials; do not commit
or share it.

| Parameter | Type | Default | Description |
| --- | --- | --- | --- |
| `skip` | boolean | `false` | If true, skip exporting the NICo MicroK8s kubeconfig |
| `sudo_password` | string | — | Optional sudo password for the MicroK8s host; defaults to ssh.password (secret) Environment alias: `NICO_SUDO_PASSWORD`. |
| `output_path` | string | `kubeconfig/nico-microk8s.yaml` | Lens-compatible kubeconfig path inside the current run report directory |

#### `deploy-nico-k3s`

Runs when `cluster_backend: k3s`. Installs the current host as a K3s server or
agent. An agent accepts a token file, never a raw token in workflow YAML. Use
`disable: [servicelb]` when MetalLB will be deployed.

| Parameter | Type | Default | Description |
| --- | --- | --- | --- |
| `skip` | boolean | `false` | If true, skip K3s installation |
| `role` | string | `server` | Install this host as a K3s server or agent |
| `server_url` | string | — | K3s server URL required for an agent |
| `token_file` | string | — | Local token file required for an agent; raw tokens are intentionally not accepted |
| `node_ip` | string | — | Node address advertised to the multi-host cluster |
| `version` | string | — | Optional pinned K3s version |
| `install_script_url` | string | `https://get.k3s.io` | K3s installer URL used when install_script_path is empty |
| `install_script_path` | string | — | Optional pre-downloaded K3s installer |
| `disable` | list of string | — | K3s packaged components to disable; use servicelb when MetalLB will be deployed |
| `use_sudo` | boolean | `true` | Use sudo for K3s installation |
| `kubeconfig_output` | string | — | Server-only destination for a copied K3s kubeconfig |

#### `configure-nico-registry-trust`

Runs when `cluster_backend: k3s`. Installs a K3s `registries.yaml` on the
current node. HTTP transport must be enabled explicitly and is intended only
for an isolated lab.

| Parameter | Type | Default | Description |
| --- | --- | --- | --- |
| `skip` | boolean | `false` | If true, skip K3s registry configuration |
| `endpoint` | string | — | Registry host and port without a URL scheme |
| `insecure` | boolean | `false` | Use explicit HTTP transport for an isolated lab registry |
| `ca_file` | string | — | Optional certificate-authority file trusted by K3s |
| `target_path` | string | `/etc/rancher/k3s/registries.yaml` | K3s registry configuration path on this node |
| `use_sudo` | boolean | `true` | Use sudo to install the K3s registry configuration |
| `restart_k3s` | boolean | `false` | Restart K3s after changing registry trust |

### Configuration Stages

#### `prepare-nico-lab-config`

Creates a detached Git worktree at `output_path` so the authoritative checkout
stays unchanged, then rewrites it for a non-high-availability lab: one
PostgreSQL and Vault replica (including single-pod Vault unseal and Raft
quorum), the schedulable-node preflight gate, the site identity, explicit L2
MetalLB pools with deterministic service VIPs, absolute `*.svc.cluster.local.`
service names, the architecture-specific Kea DHCP hook, and separate `admin`
and `oob` underlay networks from explicit CIDRs. Each lab network uses its
first host as the gateway and reserves the first five addresses; IPv6,
undersized, and overlapping ranges are rejected. These ranges are for
functional lab validation, not production network planning.

By default the generated Core site TOML sets `allow_insecure_discovery = true`
so machine-a-tron's shared source IP can be discovered. This weakens discovery
identity validation and is only for test environments. With `dpf.enabled`, the
stage activates Core's DPF configuration, keeps `allow_insecure_discovery =
false`, and uses the `build-nico-images` DPF artifacts unless the `dpf.*`
overrides are set (supply all four overrides when using prebuilt artifacts).
Set `dpf.bfb_url` to select a published BlueField-3 boot image.

Set `rms.api_url` to connect Core to RMS deployed by the standalone
[`deploy-rms`](deploy-rms.md) task; HTTP
requires the explicit lab opt-in `rms.enforce_tls: false`. Keep
`NICO_SKIP_RMS: "true"` in `deploy-nico-prerequisites.environment` when DANTE
owns the separate RMS release.

NICo creates configuration-defined network segments only when it initializes
the site database, so the lab CIDRs must be correct before Core's first
deployment. The VM-backed workspaces use `lab_admin_cidr: 192.168.49.0/24` and
`lab_oob_cidr: 192.168.50.0/24`, with MetalLB on `192.168.176.0/24`.

| Parameter | Type | Default | Description |
| --- | --- | --- | --- |
| `skip` | boolean | `false` | If true, skip NICo lab worktree generation |
| `source_path` | string | — | Path to the authoritative unified NVIDIA infra-controller checkout |
| `output_path` | string | — | Detached git worktree containing the explicit lab-only configuration |
| `replace_existing` | boolean | `false` | Replace output only when it is a registered worktree of source_path |
| `dpf` | object | — | DPF configuration; disabled by default |
| `dpf.enabled` | boolean | `true` | Enable NICo Core DPF provisioning and secure discovery in generated lab values; requires an installed DPF stack |
| `dpf.service_registry` | string | — | Registry/repository prefix reachable by DPU nodes; defaults to the DPF build result |
| `dpf.helm_repository` | string | — | OCI Helm repository reachable by DPF controllers; defaults to the DPF build result |
| `dpf.image_tag` | string | — | DPF service image tag; defaults to the DPF build result |
| `dpf.chart_version` | string | — | DPF service chart version; defaults to the DPF build result |
| `dpf.bfb_url` | string | — | Published DPU OS/BFB URL selected by NICo for BlueField-3 provisioning |
| `rms` | object | — | Optional separately deployed RMS connection; empty api_url preserves the source values |
| `rms.api_url` | string | — | Explicit HTTP(S) RMS service URL; empty preserves NICo chart defaults |
| `rms.enforce_tls` | boolean | `true` | Require HTTPS for RMS; false is an explicit isolated-lab opt-in |
| `site_name` | string | — | Lowercase site identifier written to NICo prerequisite values |
| `metallb_internal_range` | string | — | IPv4 CIDR or range for internal NICo service VIPs |
| `metallb_external_range` | string | — | IPv4 CIDR or range for external NICo service VIPs |
| `lab_admin_cidr` | string | `192.168.176.0/24` | Isolated IPv4 CIDR for the generated NICo admin network |
| `lab_oob_cidr` | string | `10.96.64.0/24` | Isolated IPv4 CIDR for the generated NICo OOB underlay network |
| `schedulable_nodes` | integer | `2` | Minimum schedulable nodes required by the generated lab preflight |
| `postgres_replicas` | integer | `1` | PostgreSQL replicas in the non-HA lab |
| `vault_replicas` | integer | `1` | Vault replicas in the non-HA lab |

#### `configure-nico`

Validates the (generated) checkout and publishes normalized values-file paths
for the prerequisites, Core, REST, Flow, site-agent, and MetalLB. Later stages
use these paths and the source path when their own fields are empty.

| Parameter | Type | Default | Description |
| --- | --- | --- | --- |
| `skip` | boolean | `false` | If true, skip NICo configuration discovery |
| `source_path` | string | — | Path to the unified NVIDIA infra-controller checkout |
| `config_directory` | string | — | Optional directory containing site-specific NICo values; defaults to helm-prereqs/values under source_path |
| `require_all` | boolean | `true` | Require values files for prerequisites, Core, REST, Flow, site-agent, and MetalLB |

### DPF and Prerequisite Stages

#### `prepare-nico-dpf`

`prepare-nico-dpf` binds the prepared runtime to the deployment configuration,
including per-service chart versions selected through `chart_registry`. Run it
after standalone VM builds and before deploying NICo core.

The DPF topology uses native mlx5 devices with direct ToR uplinks. Preparation
checks the existing VM daemon and `vm doctor`; `install-nico-vm-prereqs` owns
runtime installation and host policy. Preparation does not install native QEMU,
change AppArmor profiles, or restart the VM daemon. When reusing an existing
runtime, its client, daemon, host policy, and KVM access must already be ready.

Runs only with `dpf_lifecycle.enabled`. Consumes artifacts from
`build-nico-vm-images` and `build-nico-vm-runtime` for a ToR plus three host,
DPU, host BMC, and DPU BMC groups (13 VMs). Each pair shares native mlx5 and
board power devices. Preparation validates the artifact checksum receipt,
binds the workspace to the selected MicroK8s kubeconfig, exports the admin,
OOB, and fabric networks, and updates Core values with the modeled BF3 BFB
and service settings. Original values are retained under `dpf/runtime/backups`.
It does not build disks, helpers, containers, or charts. Missing artifacts fail
with an instruction to run the explicit build task.

The native flavor is `nico-local-doca-on-v1`, with stock HBN 3.4.0 and vendor
CNI. The ToR uses a `10.125.0.0/30` provisioning transit to the MicroK8s host.
Conflicting host routes are rejected. Artifact inputs must match the image
build; Kubernetes paths may be bound separately at deployment time.

The stock-RShim BMC image builds the checksum-pinned userspace RShim daemon
with the vendored DMA transport patch. Its source pin, patch, and C helpers
are staged into the image build context. Only DPU BMCs with a RShim host
attachment enable the guest SMMUv3 IOMMU. The daemon automatically selects DMA
when VFIO can safely own the device, otherwise retaining FIFO before a stream
starts; a failure during an active DMA stream aborts the upload. Console and
network traffic retain the TMFIFO path. Qualification must record the actual
selected transport; importing the patch alone does not establish DMA use or
an upload speed improvement. The genuine vendor BFB is unchanged.

Set `prepare-nico-dpf.dpf.dpu_boot_diagnostics: true` to enable stock-BFB
initramfs debug logging, a serial root debug shell, and early tracing from the
first installed-OS boot. The default is `false`: DANTE adds no diagnostic
kernel arguments, tracing services, or diagnostic initramfs rebuild. The
`deploy-nico` orchestrator passes this selection into its VM image build stage.
When building images separately, set `build-nico-vm-images.dpu_boot_diagnostics`
to the same value; preparation rejects mismatched artifacts. Changing the flag
requires preparing matching artifacts and a fresh DPU provisioning run; it does
not change running guests. This option requires ARM64 `stock-rshim` mode.

Merge this fragment into an existing deployment workspace to enable capture:

```yaml
tasks:
  deploy-nico:
    prepare-nico-dpf:
      dpf:
        dpu_boot_diagnostics: true
```

With diagnostics enabled, the post-install hook rebuilds the installed kernel initramfs with an
early block-event monitor, ordered before udev coldplug. The downloaded BFB
remains unchanged. Capture output is written to `/run/udev-block-events.log`;
retrieve it through the serial debug shell before rebooting if boot stalls.
The diagnostic initramfs also enables libblkid debug logging and attaches
`strace` to udev and its workers before coldplug, preserving udev's original
service security settings. Additional output is stored under the root-only
directory `/run/dante-udev-debug/`: `blkid.log`, `syscalls.log`,
`strace-status.log`, and `metadata.log`. The metadata records the boot's
clock relationship for correlating syscall and event timestamps. Tracing can
change race timing. Both capture services stop at switch-root; their output
is volatile. Initramfs rebuild or inclusion failures fail the install hook.

The stack allocates 32 GiB per worker and 12 GiB per DPU, plus BMC, ToR,
control-plane and build headroom. Workers use ordinary native KVM and the
workflow-installed firmware. This DPF enrollment profile does not enable the
standalone example's nested VMaaS virtualization. Preparation checks required
firmware paths before host configuration.

Use a dedicated lab site with admin `192.168.49.0/24`, OOB `192.168.50.0/24`,
and fabric `10.120.0.0/24`. The runtime user needs KVM access and passwordless sudo. The
stage enables MicroK8s Multus, the control-plane node label, and
bootstrap-token authentication when missing, and locks MicroK8s certificate
reissue; cleanup removes only what this runtime added.

DPF OCI chart sources require metadata-free SemVer tags: DPF fetches the raw
OCI tag, while Argo CD validates it as SemVer. For bundle versions containing
`+source`, use `pull-dsx-artifacts` to copy the published digest to a compatible
local tag such as `0.1.0-bundle-2.0.0-source.abc`, then select that version in
`chart_registry.charts`. This preserves the chart artifact without rebuilding it.
Preparation rejects `+` and `_` versions before deploying broken service sources.

The result records the workspace, asset directory and digest, stack path, PXE
image, `dpu_interface: nico-vm-oob`, and `dpu_cluster_vip: 192.168.50.232`,
which `deploy-nico-prerequisites` inherits. Build artifacts are cached under
`<working_directory>/dpf/cache` and survive DPF cleanup; changed inputs require
an explicit image build after DPF cleanup to replace the runtime. Dry-run records
archive staging and commands without building images, creating VMs, or
contacting Kubernetes.

The shared OVS CNI cache tag appends an input digest after any configured tag.
The digest covers the pinned vendor image, export/publish recipes, cache helper,
and ARM64 platform. Changed inputs select a new immutable reference and a
separate local artifact directory; older patched CNI caches are not reused.

| Parameter | Type | Default | Description |
| --- | --- | --- | --- |
| `skip` | boolean | `false` | Skip DPF modeled-hardware preparation |
| `working_directory` | string | — | Remote VM workspace; defaults to install-nico-vm-prereqs results |
| `source_path` | string | — | Prepared NICo lab checkout; defaults to configure-nico or prepare-nico-lab-config results |
| `bmc.source_path` | string | — | Optional absolute remote simulator source directory; isolated copy, or exact local commit when revision is set. Excludes repository. |
| `bmc.repository` | string | Shared infra-controller repository | Optional simulator source repository; requires a full revision. |
| `bmc.revision` | string | `d9c1c82f70a8c0829cb7fb1567676dba9d3dca4c` without source_path | Full lowercase 40-character source commit for the shared BMC builder; independent of NICo control-plane source. |
| `kubeconfig_path` | string | — | Existing single-node MicroK8s kubeconfig on the VM host |
| `kubectl_path` | string | `/snap/microk8s/current/kubectl` | Remote kubectl executable |
| `dpf` | object | — | Modeled-DPU configuration; enabled by default |
| `dpf.enabled` | boolean | `true` | Prepare the three-host DPF lab for the existing MicroK8s control plane |
| `dpf.registry` | string | — | Existing plain-HTTP registry/repository prefix; defaults to the DPF image build result |
| `dpf.image_tag` | string | — | Published NICo and DPF image tag; defaults to the DPF image build result |
| `dpf.bridge_policy` | string | `reject` | Use `adopt-empty` only to claim existing unowned lab bridges with MTU 1500, no ports, and no global addresses; active or owned bridges are rejected. |
| `dpf.bfb_mode` | string | `auto` | `auto` selects `stock-rshim` on ARM64 and `repository` on AMD64. Stock mode requires a five-image catalog without `dpu-os`; repository mode requires six images. Set `repository` explicitly when consuming the consolidated native publisher's repository-image catalog on ARM64. |
| `dpf.dpu_boot_diagnostics` | boolean | `false` | Enable stock-RShim initramfs serial root shell, verbose boot logs, block-event capture, libblkid debug logs, and udev syscall tracing. Passed to the orchestrated VM image build; separately built artifacts must match. Applies on fresh provisioning. |
| `dpf.dpu_memory_mib` | integer | `12288` | Memory per stock-BFB DPU in MiB; must be positive and match `build-nico-vm-images.dpu_memory_mib`. |
| `dpf.service_image_tag` | string | `dpf.image_tag` | DPF service container tag, independently of the NICo/PXE base image revision; use `v1` for internal services. |
| `dpf.chart_version` | string | — | Published DPF chart SemVer version; defaults to the DPF image build result |
| `dpf.scout_binary_path` | string | — | Remote ARM64 forge-scout binary; defaults to the source build result's target-arm64-local output |
| `dpf.pxe_artifact_base_image` | string | — | Base image for the modeled PXE artifacts; defaults to registry/nico:image_tag |
| `dpf.host_pxe_artifact_image` | string | — | Published x86 boot artifact image for x86 hosts; defaults to registry/boot-artifacts-x86_64:image_tag |
| `dpf.cni_artifacts_directory` | string | — | Optional remote validated OVS CNI package directory; exports the unchanged pinned vendor CNI image when omitted |
| `dpf.pod_cidr` | string | `10.1.0.0/16` | MicroK8s IPv4 pod network used by the scoped modeled-BMC Redfish routing rule |

#### `deploy-nico-prerequisites`

Runs the upstream prerequisites-only installer (`setup.sh --skip-core
--skip-rest`), preserving NICo's ordering for storage, PostgreSQL, MetalLB,
cert-manager, PKI, Vault, External Secrets, and NICo prerequisite resources.
With `dpf.enabled`, the DPF operator prerequisites are installed before
DPF-enabled Core and `NICO_SKIP_DPF` is set consistently. Set `manage: false`
when DSX already owns these services.

Helmfile chart downloads that return HTTP 429, 500, 502, 503, or 504 are retried
through a temporary Helm wrapper (`chart_download_attempts`,
`chart_download_retry_delay`); other errors fail immediately. On ARM64 hosts the
wrapper defaults to the native `ghcr.io/zalando/postgres-operator` image. Explicit
release values files take precedence over that fallback. Supply
secrets through the process environment or pre-created Kubernetes Secrets, not
`environment`.

| Parameter | Type | Default | Description |
| --- | --- | --- | --- |
| `skip` | boolean | `false` | If true, skip NICo prerequisite deployment |
| `manage` | boolean | `true` | If false, treat prerequisites as DSX-managed and record reuse without changing them |
| `dpf` | object | — | DPF configuration; disabled by default |
| `dpf.enabled` | boolean | `true` | Install the DPF operator and prerequisites before deploying DPF-enabled Core |
| `dpf.dpu_interface` | string | — | Control-plane network interface where DPF keepalived configures the DPU cluster VIP |
| `dpf.dpu_cluster_vip` | string | — | Virtual IP used by DPUs to reach the NICo control plane |
| `source_path` | string | — | Path to the unified NVIDIA infra-controller checkout; may come from configure-nico |
| `environment` | map of string to string | — | Non-secret environment overrides passed to the upstream prerequisites installer |
| `extra_args` | list of string | — | Additional supported arguments passed to helm-prereqs/setup.sh |
| `releases` | map of release name to object | `{}` | Explicit operator values overrides; supported names are `metallb`, `postgres-operator`, `cert-manager`, `vault`, `external-secrets`, `argo-cd`, `kamaji`, `maintenance-operator`, `node-feature-discovery`, and `nico-prereqs` |
| `releases.<name>.values_files` | list of string | `[]` | Unique clean absolute paths on the SSH target; checked before installation and appended in order after built-in values for that release's install/upgrade |
| `chart_download_attempts` | integer | `3` | Maximum Helmfile chart download attempts for transient HTTP errors; 1 disables retries |
| `chart_download_retry_delay` | duration | `5s` | Base delay between chart download attempts, multiplied by the failed attempt number |

For example, select a previously published operator image through a values file
on the target host:

```yaml
tasks:
  deploy-nico:
    deploy-nico-prerequisites:
      releases:
        postgres-operator:
          values_files: [/srv/dante/postgres-operator-images.yaml]
```

The referenced file can contain the chart's normal image settings:

```yaml
image:
  registry: nvcr.io
  repository: your-org/your-team/postgres-operator
  tag: v1.15.1
```

Use each selected chart's supported pull-secret settings and provision its
namespace-local credentials before installing a private image. These overrides
preserve the source charts and versions. They do not rewrite raw Kubernetes
manifests, images embedded in generated resources, or the existing MicroK8s
installation. A chart coming from the configured registry does not imply its
runtime images also come from that registry.

### NICo Release Stages

The Core, REST, Flow, and site-agent stages share the Helm release parameters
(`manage` through `timeout_seconds`). `source_path` and `values_path` default to
the `configure-nico` result, and image settings default to the
`build-nico-images` result as described above.

#### `deploy-nico-core`

Creates the legacy `forge-system` compatibility namespace and installs or
upgrades the `nico` release from the checkout's `helm/` chart. Before Helm
starts Core, the stage waits for the Patroni primary to be routed by the
`nico-pg-cluster` Service and for `nico_system_nico` sessions to be writable.
After Helm completes, DANTE records a checksum of each release-owned Deployment's
mounted ConfigMaps on its pod template and waits for rollout readiness. Changed
configuration restarts the affected pods; unchanged checksums preserve them.
For a separate Core namespace, set `postgresql_cluster` and
`postgresql_database` explicitly.

| Parameter | Type | Default | Description |
| --- | --- | --- | --- |
| `skip` | boolean | `false` | If true, skip this NICo component deployment |
| `manage` | boolean | `true` | If false, reuse a DSX-managed release without changing it |
| `source_path` | string | — | Path to the unified NVIDIA infra-controller checkout; may come from configure-nico |
| `chart_path` | string | — | Optional chart path override |
| `values_path` | string | — | Optional site-specific Helm values path; may come from configure-nico |
| `release_name` | string | — | Optional Helm release name override |
| `namespace` | string | — | Optional Kubernetes namespace override |
| `version` | string | — | Optional Helm chart version constraint |
| `values` | map of string to any | — | Additional non-secret Helm values |
| `wait` | boolean | `true` | Wait for Kubernetes resources to become ready |
| `wait_jobs` | boolean | `true` | Wait for Helm hook jobs to complete |
| `timeout_seconds` | integer | `600` | Maximum Helm wait time in seconds |
| `postgresql_namespace` | string | `postgres` | Namespace of the Core PostgreSQL cluster |
| `postgresql_cluster` | string | — | PostgreSQL cluster to check; required for a separate Core namespace |
| `postgresql_database` | string | — | Core database to check; required for a separate Core namespace |

#### `deploy-nico-rest`

Prepares the REST CA and ClusterIssuer, reference PostgreSQL resources,
optional Keycloak, and Temporal TLS resources and namespaces, then installs the
`nico-rest` umbrella chart. PostgreSQL credentials from the prerequisite stack
are passed through a protected temporary values file.

When the matching `global.visualizer` proxies are enabled, the stage starts
supervised, loopback-only Kubernetes service forwards on the NICo host and
carries them over private DANTE SSH listeners, publishing `NICo REST API`,
`NICo Temporal UI`, and `NICo Keycloak` in the Visualizer **Links** section.
With `global.visualizer.nico_ui.development_auth.enabled`, it configures the
development service account's roles in Keycloak; the Visualizer keeps the
client secret and bearer token server-side. With NICo UI Kubernetes status
enabled, it also starts the restricted Kubernetes API proxy.

| Parameter | Type | Default | Description |
| --- | --- | --- | --- |
| `skip` | boolean | `false` | If true, skip this NICo component deployment |
| `manage` | boolean | `true` | If false, reuse a DSX-managed release without changing it |
| `source_path` | string | — | Path to the unified NVIDIA infra-controller checkout; may come from configure-nico |
| `chart_path` | string | — | Optional chart path override |
| `values_path` | string | — | Optional site-specific Helm values path; may come from configure-nico |
| `release_name` | string | — | Optional Helm release name override |
| `namespace` | string | — | Optional Kubernetes namespace override |
| `version` | string | — | Optional Helm chart version constraint |
| `values` | map of string to any | — | Additional non-secret Helm values |
| `wait` | boolean | `true` | Wait for Kubernetes resources to become ready |
| `wait_jobs` | boolean | `true` | Wait for Helm hook jobs to complete |
| `timeout_seconds` | integer | `600` | Maximum Helm wait time in seconds |
| `bootstrap_dependencies` | boolean | `true` | Install the REST CA, issuer, reference PostgreSQL, optional Keycloak, and Temporal before the REST chart |
| `keycloak_enabled` | boolean | `true` | Deploy the bundled reference Keycloak identity provider during REST bootstrap |
| `rest_service_namespace` | string | `nico-rest` | Kubernetes namespace containing the NICo REST API service exposed through the Visualizer |
| `rest_service_name` | string | `nico-rest-api` | Kubernetes Service name for the NICo REST API Visualizer forward |
| `rest_service_port` | integer | `8388` | Kubernetes Service port for the NICo REST API Visualizer forward |
| `temporal_service_namespace` | string | `temporal` | Kubernetes namespace containing the Temporal UI service |
| `temporal_service_name` | string | `temporal-web` | Kubernetes Service name for the Temporal UI Visualizer forward |
| `temporal_service_port` | integer | `8080` | Kubernetes Service port for the Temporal UI Visualizer forward |
| `keycloak_service_namespace` | string | `nico-rest` | Kubernetes namespace containing the reference Keycloak service |
| `keycloak_service_name` | string | `keycloak` | Kubernetes Service name for the Keycloak Visualizer forward |
| `keycloak_service_port` | integer | `8082` | Kubernetes Service port for the Keycloak Visualizer forward |

#### `deploy-nico-openapi`

Serves the NICo REST OpenAPI specification from a DANTE-owned Swagger UI
container bound to host loopback, and opens a private SSH forward so the UI is
served through the Visualizer at `global.visualizer.openapi_proxy.path`
(published as `NICo OpenAPI` in **Links**). Swagger UI runs in **Mock Mode**:
**Try it out** returns stateless fixtures derived from the specification and
never sends requests to NICo REST.

| Parameter | Type | Default | Description |
| --- | --- | --- | --- |
| `skip` | boolean | `false` | If true, skip serving the NICo OpenAPI specification |
| `source_path` | string | — | Remote unified infra-controller checkout containing the REST OpenAPI specification |
| `spec_path` | string | `rest-api/openapi/spec.yaml` | Absolute specification path or path relative to source_path |
| `container_name` | string | `dante-nico-openapi` | DANTE-owned Swagger UI container name on the remote NICo host |
| `image` | string | — | Version-and-digest-pinned Swagger UI image; defaults to the image pinned by DANTE for browser-mock compatibility |
| `remote_host` | string | `127.0.0.1` | Remote NICo host address where the Swagger container port is published |
| `remote_port` | integer | `8091` | Remote NICo host port published for Swagger UI |

#### `deploy-nico-flow`

Installs or upgrades the Flow release. Before Helm, it pre-applies the Flow and
Temporal client certificates and waits for the Flow PostgreSQL credentials.

| Parameter | Type | Default | Description |
| --- | --- | --- | --- |
| `skip` | boolean | `false` | If true, skip this NICo component deployment |
| `manage` | boolean | `true` | If false, reuse a DSX-managed release without changing it |
| `source_path` | string | — | Path to the unified NVIDIA infra-controller checkout; may come from configure-nico |
| `chart_path` | string | — | Optional chart path override |
| `values_path` | string | — | Optional site-specific Helm values path; may come from configure-nico |
| `release_name` | string | — | Optional Helm release name override |
| `namespace` | string | — | Optional Kubernetes namespace override |
| `version` | string | — | Optional Helm chart version constraint |
| `values` | map of string to any | — | Additional non-secret Helm values |
| `wait` | boolean | `true` | Wait for Kubernetes resources to become ready |
| `wait_jobs` | boolean | `true` | Wait for Helm hook jobs to complete |
| `timeout_seconds` | integer | `600` | Maximum Helm wait time in seconds |
| `prepare_dependencies` | boolean | `true` | Pre-apply Flow certificates and wait for Vault and PostgreSQL credentials |

#### `deploy-nico-site-agent`

Installs or upgrades the site-local agent after Core, REST, and Flow are
reachable. It reuses the prior site UUID or generates one, seeds the REST site
record, pre-applies the client certificate, and creates the per-site Temporal
namespace. For an additional site, set `prepare_dependencies: false`,
`site_uuid`, and `core_address`.

| Parameter | Type | Default | Description |
| --- | --- | --- | --- |
| `skip` | boolean | `false` | If true, skip this NICo component deployment |
| `manage` | boolean | `true` | If false, reuse a DSX-managed release without changing it |
| `source_path` | string | — | Path to the unified NVIDIA infra-controller checkout; may come from configure-nico |
| `chart_path` | string | — | Optional chart path override |
| `values_path` | string | — | Optional site-specific Helm values path; may come from configure-nico |
| `release_name` | string | — | Optional Helm release name override |
| `namespace` | string | — | Optional Kubernetes namespace override |
| `version` | string | — | Optional Helm chart version constraint |
| `values` | map of string to any | — | Additional non-secret Helm values |
| `wait` | boolean | `true` | Wait for Kubernetes resources to become ready |
| `wait_jobs` | boolean | `true` | Wait for Helm hook jobs to complete |
| `timeout_seconds` | integer | `600` | Maximum Helm wait time in seconds |
| `core_address` | string | — | Explicit Core gRPC host:port for a separately registered site; required outside the default nico-rest namespace |
| `prepare_dependencies` | boolean | `true` | Prepare the site record, NICo client certificate, and per-site Temporal namespace |
| `site_uuid` | string | — | Stable UUID for this NICo site; reuses the prior site-agent UUID or generates one when omitted |
| `site_name` | string | — | Site name used to seed the REST site record; defaults to siteName in helm-prereqs/values.yaml |
| `organization` | string | `ncx` | NICo organization used for the REST site record |
| `flow_enabled` | boolean | `true` | Enable the site-agent Flow gRPC integration |

### Simulator Stages

#### `register-nico-simulator-site`

Runs only with `simulator_site_lifecycle.enabled`. Creates a separate simulator
Site through the provider REST API, validated against the deployed OpenAPI
contract. Reruns reuse a site with the exact name and `deployment_id`;
unrelated same-name sites and `protected_site_ids` are rejected. Site creation
normally returns `Pending`; pair a dedicated site agent with its own Core
before enrollment. Supply `api_client_secret` in a private workspace file.

| Parameter | Type | Default | Description |
| --- | --- | --- | --- |
| `skip` | boolean | `false` | Skip simulator site registration |
| `source_path` | string | — | Local NICo source checkout containing the deployed REST OpenAPI contract |
| `site_name` | string | — | Exact name of the separate simulator site |
| `deployment_id` | string | — | Stable deployment ownership identifier retained across reruns |
| `protected_site_ids` | list of string | — | Existing site UUIDs that this workflow must never adopt |
| `api_base_url` | string | — | NICo REST origin, without the API route |
| `api_token_url` | string | — | OAuth2 client-credentials token endpoint |
| `api_client_id` | string | — | Provider service-account client ID |
| `api_client_secret` | string | — | Provider service-account client secret (secret) |
| `organization` | string | — | NICo organization |
| `timeout_seconds` | integer | `120` | Overall registration deadline |

#### `import-nico-expected-inventory`

Runs only with `simulator_site_lifecycle.enabled`. Reconciles a JSON manifest
of `expected-machine`, `expected-rack`, `expected-switch`, and
`expected-power-shelf` records through the site-scoped Expected Resource APIs.
All entries and API routes are validated before writing; each write is read
back; reruns resume from current API state. Records are never deleted, and
protected sites never receive inventory. `site_id` defaults to the
`register-nico-simulator-site` result. `inventory_file` defaults to the preceding
`prepare-nico-simulator-inventory` task result. Relative `inventory_file` paths resolve
against the workspace; the manifest is limited to 32 MiB and 20000 entries.
Expected records describe intended equipment only; import does not prove
discovery or readiness.

| Parameter | Type | Default | Description |
| --- | --- | --- | --- |
| `machine_batch_size` | integer | `100` | Use the Expected Machine batch API for new machines, 1 to 100; zero uses individual writes |
| `concurrency` | integer | `8` | Concurrent independent REST reconciliations, 1 to 32; racks finish before devices |
| `request_timeout_seconds` | integer | `120` | Per-request deadline for synchronous NICo workflows |
| `skip` | boolean | `false` | Skip expected inventory import |
| `source_path` | string | — | Local NICo checkout containing the deployed REST OpenAPI contract |
| `inventory_file` | string | Prepare-inventory result | JSON inventory manifest containing site-scoped ExpectedResourceSpec records |
| `site_id` | string | — | Target site UUID; defaults to register-nico-simulator-site result |
| `protected_site_ids` | list of string | — | Site UUIDs that must never receive this inventory |
| `api_base_url` | string | — | NICo REST origin, without the API route |
| `api_token_url` | string | — | OAuth2 token endpoint |
| `api_client_id` | string | — | Provider service-account client ID |
| `api_client_secret` | string | — | Provider service-account client secret (secret) |
| `organization` | string | — | NICo organization |
| `timeout_seconds` | integer | `900` | Overall import deadline |

### VM Lifecycle Stages

#### `install-nico-vm-prereqs`

Runs with `vm_lifecycle` (before `prepare-nico-dpf` when DPF is enabled).
Installs the VM runtime and image-build dependencies with apt (x86 and ARM
QEMU, QEMU user emulation, iPXE, OVMF/AAVMF, the AArch64 cross compiler,
Skopeo, and supporting tools), Packer from HashiCorp's apt repository, and the
`vm` executable at `<working_directory>/bin/vm` (never `/usr/local/bin`). By
default the executable is the DANTE-container-bundled artifact for the target
architecture; the `*_vm_binary_*` fields are development overrides (set at
most one).

The host must provide `/dev/kvm` and `/dev/vhost-vsock`; if the target is a
VM, enable nested virtualization first. Otherwise set `vm_lifecycle: false`.
The SSH user needs passwordless sudo or a protected sudo password. The stage
installs DANTE-owned AppArmor and udev rules, grants KVM and vhost-vsock
access, enables user lingering, starts the per-user `vm-daemon.service` (pinned
to one homogeneous CPU class on ARM64), and finishes with `vm doctor`. Package,
`kvm` group, and lingering ownership markers let `uninstall-nico-vm-prereqs`
remove only what DANTE added.

The host scripts that later stages run support Python 3.10.12 or later, so an
Ubuntu 22.04 host needs current `jammy-updates` packages (Ubuntu 22.04.0 ships
3.10.4, which lacks the `tarfile` extraction filters). Python 3.10 has no
`tomllib`, so the stage also installs `python3-tomli`, which the DPF scripts
use in its place.

| Parameter | Type | Default | Description |
| --- | --- | --- | --- |
| `skip` | boolean | `false` | If true, skip NICo VM prerequisite installation |
| `mode` | string | `install` | `existing` applies host policy to the installed `working_directory/bin/vm` and validates its running daemon, without package installation or builds. Requires passwordless sudo and rejects binary/source overrides. |
| `working_directory` | string | — | Absolute remote directory that owns the vm executable, embedded stack assets, build outputs, and runtime state |
| `local_vm_binary_path` | string | — | Optional controller-local vm executable overriding the DANTE-container-bundled binary; configure only one override source |
| `remote_vm_binary_path` | string | — | Optional existing remote vm executable overriding the DANTE-container-bundled binary; configure only one override source |
| `remote_vm_source_path` | string | — | Optional remote vm source checkout overriding the DANTE-container-bundled binary; configure only one override source |
| `vm_binary_sha256` | string | — | Optional expected SHA-256 digest verified after staging or building the workspace-local vm executable |
| `runtime_user_id` | integer | `0` | Non-root UID granted KVM and vhost-vsock access; zero selects the SSH user UID |
| `sudo_password` | string | — | Optional sudo password for apt and host-policy changes; defaults to ssh.password (secret) Environment alias: `NICO_VM_SUDO_PASSWORD`. |

#### `deploy-nico-vms`

Without DPF, creates a scalable managed-host lab: with `machines: M`, `4M`
guests (host, DPU, host BMC, and DPU BMC per group) and `M+2` networks,
attached to NICo through Multus. `force_inject: N` registers groups `1..N`
directly through Forge `DiscoverMachine`; groups `N+1..M` boot blank DPUs and
are onboarded by `exercise-nico-machine-flow`. The stage rebuilds the ARM64
Scout, DPU agent, and DHCP server from `infra_controller_path`, reuses cached VM
images whose inputs match, builds PXE artifacts, reconciles NICo's lab network
segments, and snapshots every NICo resource it patches so
`destroy-nico-vms` can restore it exactly. The VM host and the single-node
MicroK8s host must be the same SSH target; one lab is supported per host.

Both profiles share one BMC image recipe and simulator implementation. See
[shared BMC source configuration](../Clients/nico-vm.md#shared-bmc-source).
Set this stage's `bmc` fields for non-DPF builds; DPF uses the source configured
on `prepare-nico-dpf`. `bmc_image` and source overrides are mutually exclusive.

With `dpf.enabled`, it starts the 13-VM DPF stack prepared by
`prepare-nico-dpf` (`machines: 3`), advertises the host OOB address to DPF,
and waits for the selected BFB to become Ready before enrollment. Set
`dpf.control_plane_only: true` to reconcile only the DPU-facing API endpoint
and certificate of an activated deployment.

With `hardware_only: true`, the stage starts only the emulated hardware for an
external controller: the `4M` host, DPU and BMC guests and their `M+2`
networks. It builds no NICo software, needs no `infra_controller_path`,
`kubeconfig_path` or Kubernetes cluster, attaches nothing to NICo, and skips
direct DPU registration and NICo verification. Every DPU starts from the blank
target image, so `force_inject` must be `0` and `dpf.enabled` must be `false`.
BMCs behave as standalone BMCs: authenticated Redfish on port 443, each with its
own self-signed certificate named after the BMC guest and kept across BMC
restarts. The certificate and the factory credentials of the BMC profile are
what the external controller uses to ingest the machines.

The external controller must serve DHCP on the `bmc-admin` network. Each BMC
guest waits up to 600 seconds for a DHCP lease and starts its Redfish listener
only after it gets one; in attached mode NICo's DHCP server provides that
lease. The stage does not wait for the BMCs, so it reports success once the
guests start. A controller that runs as a second stack on the same `vm`
daemon reaches `bmc-admin` directly. For a controller on the host, set
`hardware_export_networks: true`: after the stack starts, the stage exports
the lab networks to the host bridges `nico-vm-admin`, `nico-vm-fabric` and
`nico-vm-host-N`, using `sudo_password` (or `ssh.password`) for the bridge
operations.

`deploy-nico` checks this mode when the task initializes, before any stage
runs. With `vm_lifecycle` and `hardware_only` enabled, it requires
`dpf.enabled: false`, `force_inject: 0`, `recreate_hosts: false` and
`exercise-nico-machine-flow.skip: true`, because those stages need a NICo
control plane after `deploy-nico-vms`. It also rejects
`dpf_lifecycle.enabled: true` and `deploy-nico-vms.bundle.reference`, because
hardware-only mode uses neither the DPF artifacts nor a VM bundle. The stages before the VM lifecycle still
run unless they are skipped (see [Overview](#overview)).

```yaml
tasks:
  deploy-nico:
    deploy-nico-vms:
      hardware_only: true
      machines: 3
      force_inject: 0
      dpf:
        enabled: false
      bmc_image: registry.example.com/nico/bmc-mock:published
    exercise-nico-machine-flow:
      skip: true
```

Callers that run `examples/nico-local/run.sh` directly select the same mode
with environment variables:

| Variable | Default | Description |
| --- | --- | --- |
| `NICO_LOCAL_MODE` | `attached` | `attached` builds and attaches NICo; `hardware-only` starts only the hardware and takes no arguments |
| `NICO_HARDWARE_VM_MANIFESTS` | `NICO_LOCAL_VM_MANIFEST` | Colon-separated stack manifests started one at a time. With more than one, the shared `bmc-admin`, `fabric` and `host-link-N` networks are created first. `down.sh` takes down the same stacks and, with more than one, the shared networks |
| `NICO_HARDWARE_IMAGE_BUILDER` | — | Executable that publishes the stack images instead of `vm stack build`; it reruns only when the manifests or `NICO_HARDWARE_IMAGE_INPUT` change |
| `NICO_HARDWARE_IMAGE_INPUT` | — | Regular file identifying the builder's images, such as an image lock; required with `NICO_HARDWARE_IMAGE_BUILDER` |
| `NICO_HARDWARE_PRE_UP_HOOK` | — | Executable run after the networks exist and before the first stack starts |
| `NICO_HARDWARE_EXPORT_NETWORKS` | `false` | Export the lab networks to host bridges, for a controller that runs on the host outside the stacks. A controller in the stack (a second manifest) uses the networks directly. With role stacks the networks are exported before the pre-up hook and after the stacks start; with a single manifest, which creates its own networks, after its stack starts |

The BMC guest reads its standalone settings from the VM environment, which
`hardware_only` sets on every BMC:

| Variable | Default | Description |
| --- | --- | --- |
| `BMC_PORT` | `8443` | Redfish listener port |
| `BMC_REDFISH_AUTH` | `false` | Require Redfish authentication with the profile credentials |
| `BMC_TLS_CERTIFICATE` | `image` | `image` uses the certificate built into the BMC image; `self-signed` generates a per-BMC certificate once and keeps it across restarts |
| `BMC_TLS_SERVER_NAME` | `nico-local-<role>-bmc-<index>` | Subject and DNS name of the self-signed certificate; a change replaces the certificate |

VM startup uses the build-produced `deploy-vm.yaml`, which pins native device
packages by digest and contains no image build recipes. The stage rejects a
missing or stale deployment stack before activating the lab. This removes
implicit device compilation from VM startup. `prepare-nico-dpf` also consumes
prepared artifacts without invoking a build.

When modeled DPUs are already enrolled, reruns preserve their controller-owned
disks and power state. Guest DNS refresh waits until the DPUs are Ready, and
`exercise-nico-machine-flow` performs the final stack verification after
provisioning. A host or link powered down during installation is not treated as
a failed fresh VM launch.

| Parameter | Type | Default | Description |
| --- | --- | --- | --- |
| `skip` | boolean | `false` | If true, skip NICo managed-host VM deployment |
| `working_directory` | string | — | Absolute remote NICo VM working directory; may come from install-nico-vm-prereqs |
| `infra_controller_path` | string | — | Remote unified infra-controller checkout used for ARM64 Scout, agent, DHCP, iPXE, and PXE artifact builds |
| `kubeconfig_path` | string | — | Remote kubeconfig for the single-node NICo MicroK8s cluster |
| `kubectl_path` | string | `/snap/microk8s/current/kubectl` | Remote kubectl executable used for Multus attachment and NICo readiness |
| `bmc.source_path` | string | — | Optional absolute remote simulator source directory; isolated copy, or exact local commit when revision is set. Excludes repository. |
| `bmc.repository` | string | Shared infra-controller repository | Optional simulator source repository; requires a full revision. |
| `bmc.revision` | string | `d9c1c82f70a8c0829cb7fb1567676dba9d3dca4c` without source_path | Full lowercase 40-character source commit for the shared BMC builder; independent of NICo control-plane source. |
| `bmc_source_repository`, `bmc_source_revision` | string | — | Legacy non-DPF aliases for `bmc.repository` and `bmc.revision`; explicit `bmc` fields take precedence. |
| `bmc_image` | string | — | BMC mock image consumed by the VM stack; the embedded builder default is used when empty |
| `dpu_agent_image` | string | — | ARM64 NICo DPU agent image consumed by DPU VMs; the embedded builder default is used when empty |
| `dhcp_server_image` | string | — | ARM64 NICo DHCP server image consumed by DPU VMs; the embedded builder default is used when empty |
| `pxe_artifact_image` | string | — | PXE artifact image injected into nico-pxe; the embedded builder default is used when empty |
| `pxe_builder_base_image` | string | — | Base image used to prepare the native-architecture PXE build container |
| `pxe_artifact_base_image` | string | — | ARM64 boot-artifact image used by the generated native-architecture PXE artifact image; defaults to boot-artifacts-aarch64 published by build-nico-images, using loopback when DANTE deployed the registry on the build host |
| `core_image` | string | — | NICo Core image copied into the DPU agent image |
| `runtime_image` | string | — | Runtime base image for the DPU agent image |
| `machines` | integer | `3` | Number of managed-host groups to create; each group contains one host, one DPU, one host BMC, and one DPU BMC |
| `force_inject` | integer | `0` | Number of leading managed-host groups to inject through the direct agent-registration path; remaining groups are reserved for full lifecycle onboarding |
| `dpu_factory_bmc_password` | string | `0penBmc` | Factory root password exposed by disposable DPU BMCs and seeded as NICo's global DPU factory default (secret) Environment alias: `NICO_VM_DPU_FACTORY_BMC_PASSWORD`. |
| `sudo_password` | string | — | Optional sudo password for Multus and host bridge operations; defaults to ssh.password (secret) Environment alias: `NICO_VM_SUDO_PASSWORD`. |
| `dpf` | object | — | Modeled-DPU deployment through DPF; enabled by default |
| `dpf.enabled` | boolean | `true` | Deploy the prepared three-host DPF topology against existing MicroK8s; requires prepare-nico-dpf |
| `dpf.discovery_retry_seconds` | integer | `0` | Explicit VM-lab NICo reboot retry interval. Zero preserves the existing setting; otherwise at least 300 seconds. Updates controller configuration and rolls the API through DANTE. |
| `dpf.host_memory_mib` | integer | `0` | Managed host memory at VM deployment; zero preserves the prepared stack, otherwise at least 4096 MiB. DPU memory is unchanged. |
| `dpf.control_plane_only` | boolean | `false` | Reconcile only the DPU-facing API endpoint and server certificate of an activated DPF deployment; do not operate on VMs or retry provisioning |
| `hardware_only` | boolean | `false` | Start only the emulated hardware (hosts, DPUs, their BMCs and networks) for an external controller: no NICo builds, infra-controller checkout, Kubernetes or attachment. BMCs serve authenticated Redfish on port 443 with their own self-signed certificates. Requires `dpf.enabled: false` and `force_inject: 0`; no `bundle.reference`; `deploy-nico` also requires `recreate_hosts: false`, `exercise-nico-machine-flow.skip: true` and `dpf_lifecycle.enabled: false` |
| `hardware_export_networks` | boolean | `false` | With `hardware_only`, export the lab networks to the host bridges `nico-vm-admin`, `nico-vm-fabric` and `nico-vm-host-N` after the stack starts, for a controller that runs on the host. The controller must serve DHCP on `bmc-admin`. Rejected without `hardware_only` |
| `nested_virtualization` | boolean | `false` | Start ARM64 managed hosts with the virtual EL2 exposed (QEMU machine virt,virtualization=on) so guests running on them get /dev/kvm; needs the station kernel booted with kvm-arm.mode=nested and install-vmaas-host-qemu (QEMU 10.1.0+). VMaaS labs only; no effect on amd64 hosts |

#### `recreate-nico-hosts`

Runs only with `recreate_hosts: true`. Recreates the selected managed-host
guests from the current `deploy-nico-vms` inputs after a recreate-class change
such as `deploy-nico-vms.nested_virtualization`. DPUs, BMCs, networks, and
NICo attachments stay up; the hosts re-enter NICo through PXE and the deploy
markers are refreshed.

| Parameter | Type | Default | Description |
| --- | --- | --- | --- |
| `skip` | boolean | `false` | If true, skip recreate-nico-hosts |
| `working_directory` | string | — | Absolute remote NICo VM working directory; defaults to deploy-nico-vms / install-nico-vm-prereqs results or the deploy-nico-vms setting |
| `host_numbers` | list of integer | — | Managed-host numbers to recreate (1..machines); empty recreates every host |
| `expect_disk_gib` | integer | `0` | Root disk virtual size (GiB) each recreated blank host must have; 0 means the blank-host image size (128G, blank-host/Image.pkr.hcl), a negative value disables the check |
| `expect_qemu` | string | — | Optional system emulator every recreated host must run on (for example /opt/qemu/bin/qemu-system-aarch64 after install-vmaas-host-qemu); the running vm daemon must carry the matching VM_QEMU_SYSTEM_AARCH64 override. Defaults to the install-vmaas-host-qemu result when present |

#### `exercise-nico-machine-flow`

Without DPF, fully onboards the groups that `deploy-nico-vms` did not inject:
reconciles DPU BMC credentials, waits for the Site to be `Registered`, creates
or reuses the Expected Machines, enables Site Explorer Machine creation, waits
for Core to link every Expected Machine, re-arms the blank DPUs for PXE, waits
for DPU and host readiness and REST Machine association, submits one power
action, and optionally runs on-demand Machine validation. `register_only: true`
stops after the Core linkage barrier. With `dpf.enabled`, it registers DPF
Expected Machines, waits for DPF provisioning, and verifies DPU and host
readiness without power or validation mutations.

Before either flow, the stage preserves per-MAC root BMC credentials already
readable by Forge, including passwords rotated by Site Explorer. If Forge
cannot read a credential, Dante resolves the exact MAC and IP from Forge's
interface inventory and verifies the configured credential with a Redfish
session before supplying it. Missing DHCP inventory is polled for at most
30 seconds; ambiguous or invalid addresses fail immediately.
The session is removed after verification;
authentication, transport, ambiguous inventory, and cleanup errors stop the
stage without writing that credential. Forge's status response does not
distinguish absence from a credential-backend error, and its write API has no
atomic create-if-absent operation. Dante checks the status again immediately
before writing and preserves a credential that became readable meanwhile.
Existing but incorrect credentials require explicit repair through NICo's
credential administration API; this stage does not replace them automatically.

Both VM stacks register `hostLifecycleProfile.disableLockdown: true`, matching
the vendored examples' policy of not exercising physical-host lockdown.
DPU provisioning and final NICo host readiness are still required.

`api_organization` must match `deploy-nico-site-agent.organization`. Supply
`NICO_MACHINE_FLOW_CLIENT_SECRET` when the Visualizer configuration does not
already contain the development service-account secret. Expected Machines
created here are labeled as DANTE-owned; `destroy-nico` deletes only records
with `created: true` unless configured otherwise. See
[Task control settings](#task-control-settings) for the required retry
settings.

Forwarded token requests use the Visualizer Keycloak tunnel host and port when
NICo UI development auth is enabled, matching the issuer configured by
`deploy-nico-rest`. Otherwise they use `keycloak.nico-rest:8082`, matching the
reference REST chart's `externalBaseURL`. The internal `baseURL` used to fetch
signing keys does not determine the trusted token issuer.
Set `api_token_host` explicitly if REST trusts a different issuer; this changes
the HTTP Host header while retaining the private tunnel connection.

| Parameter | Type | Default | Description |
| --- | --- | --- | --- |
| `skip` | boolean | `false` | If true, skip the live NICo Machine flow |
| `working_directory` | string | — | Remote NICo VM workspace; may come from deploy-nico-vms |
| `source_path` | string | — | Unified NICo checkout used to validate the deployed OpenAPI contract |
| `machines` | integer | `3` | Number of managed-host groups the Site's VM fleet contains; only used to derive topology when this task is not chained after deploy-nico-vms in the same workflow run |
| `force_inject` | integer | `0` | Number of leading managed-host groups already injected through the direct agent-registration path; excluded from standalone topology because they never produce a BMC-driven Core Machine link candidate for this flow to observe. Only used when this task is not chained after deploy-nico-vms |
| `site_name` | string | `nico-local-dns-lab` | Exact NICo Site name that owns the VM-backed machines |
| `api_base_url` | string | — | Optional NICo REST base URL; defaults to the private Visualizer REST forward |
| `api_token_url` | string | — | Optional Keycloak token URL; defaults to the private Visualizer Keycloak forward |
| `api_token_host` | string | — | HTTP Host for the forwarded Keycloak token request; must match REST externalBaseURL. Defaults to the normalized Visualizer Keycloak tunnel host and port when NICo UI development auth is enabled, otherwise keycloak.nico-rest:8082 |
| `api_client_id` | string | — | Optional provider-admin service-account client ID; defaults to NICo UI development auth |
| `api_client_secret` | string | — | Optional provider-admin service-account secret; defaults to NICo UI development auth (secret) Environment alias: `NICO_MACHINE_FLOW_CLIENT_SECRET`. |
| `api_organization` | string | — | NICo organization used in REST paths; defaults to the NICo UI organization |
| `api_insecure_skip_verify` | boolean | `false` | Allow an explicitly trusted lab endpoint with a self-signed TLS certificate |
| `default_bmc_username` | string | `root` | Factory BMC username registered on the disposable NICo VM Expected Machines |
| `site_root_password` | secret string | `nico-local-rotated` | Site-wide BMC rotation target reconciled before VM enrollment |
| `uefi_password` | secret string | `nico-local-uefi` | Non-empty host and DPU UEFI defaults reconciled before VM enrollment |
| `default_bmc_password` | string | `factory_password` | Factory BMC password registered on the disposable NICo VM Expected Machines (secret) Environment alias: `NICO_VM_BMC_FACTORY_PASSWORD`. |
| `dpu_factory_bmc_password` | string | `0penBmc` | Initial root password verified against an inventoried DPU BMC before supplying an unreadable Forge credential; existing readable credentials are preserved (secret). Environment alias: `NICO_VM_DPU_FACTORY_BMC_PASSWORD`. |
| `sudo_password` | string | — | Optional sudo password for host admin-fabric bridge operations during host re-arming; defaults to ssh.password (secret) Environment alias: `NICO_VM_SUDO_PASSWORD`. |
| `bmc_image` | string | — | BMC image used when a blank DPU guest must be recreated |
| `dpu_agent_image` | string | — | DPU agent image used when a blank DPU guest must be recreated |
| `dhcp_server_image` | string | — | DHCP server image used when a blank DPU guest must be recreated |
| `register_only` | boolean | `false` | Stop after Expected Machine creation or reuse and direct Core linkage without DPU rearming, REST association, power, or validation |
| `dpf` | object | — | DPF configuration; disabled by default |
| `dpf.enabled` | boolean | `true` | Register DPF Expected Machines, wait for controller-driven provisioning, and verify DPU and enrolled host readiness; register_only stops after registration |
| `poll_interval_seconds` | integer | `5` | Seconds between task-owned NICo and VM observations |
| `discovery_timeout_seconds` | integer | `3600` | Maximum seconds to wait for BMC DHCP inventory and credential reconciliation, session initialization, Site registration, direct Core linkage, REST Expected Machine association, and host readiness |
| `dpu_enrollment_timeout_seconds` | integer | `1200` | Maximum seconds to wait for all PXE-installed DPU agents to enroll |
| `power_timeout_seconds` | integer | `300` | Maximum seconds to observe the selected host reboot and return to Ready |
| `power_machine_number` | integer | `0` | Disposable NICo VM host number to exercise; zero selects the first host reserved for full lifecycle onboarding |
| `power_action` | string | `ForceRestart` | NICo Machine power action submitted exactly once |
| `acknowledge_attached_instance` | boolean | `false` | Acknowledge disruption when the selected Machine has an attached Instance |
| `run_machine_validation` | boolean | `true` | Launch and poll an asynchronous on-demand Machine validation run |
| `validation_timeout_seconds` | integer | `7200` | Maximum seconds to wait for the Machine validation run |

### Validation and Reporting Stages

#### `validate-nico-hardware`

Runs only with `hardware_validation: true`. Measures TCP reachability for BMC,
Redfish, DHCP, PXE, or DPU-facing endpoints. Reachability is not a claim of
complete machine lifecycle validation.

| Parameter | Type | Default | Description |
| --- | --- | --- | --- |
| `skip` | boolean | `false` | If true, skip NICo hardware-network validation |
| `checks` | list of objects | — | Hardware-facing TCP endpoints that must be reachable from the DANTE host |
| `checks[].name` | string | — | Descriptive name for the BMC, Redfish, DHCP, PXE, or DPU endpoint |
| `checks[].address` | string | — | TCP host and port to probe |
| `checks[].timeout_seconds` | integer | `5` | Connection timeout for this endpoint |

#### `diagnose-nico`

Always runs. Performs read-only inspection over SSH and streams host, Docker,
registry, MicroK8s, Kubernetes, Helm, pod-description, and container-log state
into the report. Its structured inventory records the infra-controller
revision, Kubernetes version, Helm releases, image IDs, and SHA-256 hashes of
selected configuration files. Secret contents, Helm values, and credentials are
never printed.

| Parameter | Type | Default | Description |
| --- | --- | --- | --- |
| `skip` | boolean | `false` | If true, skip NICo Kubernetes diagnostics |
| `source_path` | string | — | Unified infra-controller checkout used to record the deployed source revision; may come from configure-nico |
| `config_paths` | list of string | — | Configuration files hashed into the deployment inventory; defaults to configure-nico values paths |
| `namespaces` | list of string | — | Namespaces whose resources, pod descriptions, and logs are captured |
| `tail_lines` | integer | `-1` | Maximum current and previous log lines captured per container; -1 captures all available lines |
| `follow_seconds` | integer | `15` | Seconds to follow live stdout and stderr from every current Kubernetes pod after the snapshot |
| `registry_name` | string | `nico-registry` | Remote local registry container to inspect |

#### `validate-nico`

Always runs. Runs NICo's `helm-prereqs/health-check.sh` when a checkout is
available and checks namespace stability and exact workload and Service
readiness. When `namespaces` or `resources` are omitted, DANTE applies its
default gates for the Core, REST, Keycloak, Flow, Temporal, PostgreSQL, Vault,
cert-manager, External Secrets, MetalLB, and local-path-storage workloads;
supplying any entry replaces the complete default list. After readiness passes,
`api_validation_mode: probe` requests `api_url`, and `lifecycle` runs the
authenticated read-only NICo API suite, creating temporary REST and Keycloak
forwards when needed. Bearer tokens and client secrets are never recorded.

| Parameter | Type | Default | Description |
| --- | --- | --- | --- |
| `skip` | boolean | `false` | If true, skip NICo validation |
| `fail_on_error` | boolean | `true` | Return a task error when a required NICo health gate fails |
| `source_path` | string | — | Unified NICo checkout; may come from configure-nico |
| `run_upstream_health_check` | boolean | `true` | Run helm-prereqs/health-check.sh when a NICo source path is available |
| `stability_seconds` | integer | `30` | Seconds between readiness samples; pod counts and restart totals must remain unchanged |
| `namespaces` | list of objects | — | Namespace health gates; specifying any entries replaces the complete default namespace list |
| `namespaces[].name` | string | — | Kubernetes namespace to inspect |
| `namespaces[].required` | boolean | `true` | Fail validation when this namespace has no pods or cannot be queried |
| `resources` | list of objects | — | Exact unified-runtime workload and Service readiness gates; specifying any entries replaces the complete default resource list |
| `resources[].component` | string | — | NICo component reported when this resource fails |
| `resources[].kind` | string | — | Kubernetes resource kind: Deployment, StatefulSet, DaemonSet, or Service |
| `resources[].namespace` | string | — | Kubernetes namespace containing the resource |
| `resources[].name` | string | — | Kubernetes resource name |
| `resources[].required` | boolean | `true` | Fail validation when the resource is absent or unready |
| `resources[].require_endpoints` | boolean | `true` | For Services, require at least one ready EndpointSlice or Endpoints address |
| `api_validation_mode` | string | `disabled` | API validation mode: disabled, probe, or lifecycle; lifecycle runs the authenticated read-only NICo API suite after readiness passes |
| `api_url` | string | — | Complete NICo readiness or API URL requested in probe mode |
| `api_expected_status` | integer | `200` | Required HTTP response status in probe mode |
| `api_timeout_seconds` | integer | `15` | HTTP request timeout for API validation |
| `api_insecure_skip_verify` | boolean | `false` | Allow an explicitly trusted lab endpoint with a self-signed TLS certificate |
| `api_base_url` | string | — | Optional NICo REST base URL; lifecycle mode defaults to the configured private Visualizer REST forward |
| `api_token_url` | string | — | Optional Keycloak token URL; lifecycle mode defaults to the configured private Visualizer Keycloak forward |
| `api_client_id` | string | — | Optional read-only validation service-account client ID; defaults to global.visualizer.nico_ui.development_auth.client_id |
| `api_client_secret` | string | — | Optional read-only validation service-account secret; defaults to the server-only NICo UI development secret (secret) Environment alias: `NICO_LIFECYCLE_CLIENT_SECRET`. |
| `api_organization` | string | — | NICo organization used in authenticated read-only API paths; defaults to the embedded NICo UI organization |
| `environment_type` | string | `simulator` | Validation environment classification: simulator, physical, or mock |
| `expected_machine_count` | integer | `1` | Minimum discovered-machine collection size required by the read-only API suite |

#### `analyze-nico-run`

Always runs. Writes a portable `analysis/` bundle for the Visualizer Analysis
tab: `manifest.json`, `bundle-check.json`, `run-summary.json`,
`run-summary.html`, the authoritative `nico-lifecycle-evidence.json`, a
sanitized task-log snapshot, and optionally `telemetry/metrics.json` and
`analysis/system/` host, Docker, GPU, network, and MicroK8s command output.
Lifecycle areas the run could not prove are recorded as `not_exercised` or
`not_evaluated`. Redaction and the final secret scan cannot be disabled.

| Parameter | Type | Default | Description |
| --- | --- | --- | --- |
| `skip` | boolean | `false` | If true, skip NICo lifecycle analysis generation |
| `title` | string | `NICo Full Lifecycle Run Analysis` | Title displayed in the Visualizer Analysis tab |
| `output_dir` | string | — | Analysis output directory; defaults to the analysis directory beside the active engine report |
| `include_system_snapshot` | boolean | `true` | Capture a read-only system snapshot from the remote NICo host |
| `include_system_artifacts` | boolean | `true` | Capture detailed host, Docker, GPU, network, and MicroK8s command output from the remote NICo host |
| `include_metrics` | boolean | `true` | Export the in-process DANTE metrics snapshot into the portable analysis bundle |
| `registry_name` | string | `nico-registry` | Registry container included in the system snapshot |

## Example

This example is based on
[`dante-deploy-nico-microk8s.yaml`](https://github.com/NVIDIA/dante/blob/main/docs/examples/dsx/dante-deploy-nico-microk8s.yaml).
It deploys NICo on MicroK8s with the VM lifecycle enabled and the optional DPF
and simulator-site stages disabled.

```yaml
global:
  environment: microk8s
  exec_mode: standard
  block_on_exit: always
  visualizer:
    enabled: true
    host: 0.0.0.0
    port: 8888
    openapi_proxy:
      enabled: true
      path: /proxy/nico-openapi/
      local_host: 127.0.0.1
      local_port: 8091
    nico_ui:
      enabled: true
      path: /nico-ui/
      data_mode: live
      organization: test-org
      nico_api_base_path: /proxy/nico-rest/
      development_auth:
        enabled: true
        client_id: ncx-service
        client_secret: nico-local-secret
      kubernetes_status: true
      kubernetes_api_base_path: /proxy/nico-k8s/
    nico_kubernetes_proxy:
      enabled: true
      path: /proxy/nico-k8s/
      local_host: 127.0.0.1
      local_port: 18001
    nico_rest_proxy:
      enabled: true
      path: /proxy/nico-rest/
      local_host: 127.0.0.1
      local_port: 18388
    temporal_proxy:
      enabled: true
      path: /proxy/nico-temporal/
      local_host: 127.0.0.1
      local_port: 18088
    keycloak_proxy:
      enabled: true
      path: /proxy/nico-keycloak/
      local_host: 127.0.0.1
      local_port: 18082

k8s:
  kubeconfig_path: /home/username1/.kube/config

ssh:
  ip_address: nico-host-1

tasks:
  deploy-nico:
    # exercise-nico-machine-flow submits non-idempotent NICo mutations.
    max_retries: 1
    min_successes: 1
    cluster_backend: microk8s
    dpf_lifecycle:
      enabled: false
    simulator_site_lifecycle:
      enabled: false
    vm_lifecycle: true
    recreate_hosts: false
    hardware_validation: false

    checkout-nico-source:
      repository: REPLACE_WITH_INFRA_CONTROLLER_REPOSITORY
      revision: REPLACE_WITH_INFRA_CONTROLLER_REVISION
      source_path: /home/username1/nico/infra-controller-fork

    validate-nico-build-host:
      source_path: /home/username1/nico/infra-controller-fork
      minimum_disk_gb: 150

    deploy-nico-registry:
      address: nico-host-1
      port: 5000

    validate-nico-registry:
      endpoint: nico-host-1:5000
      scheme: http
      tag: REPLACE_WITH_INFRA_CONTROLLER_GIT_SHA

    build-nico-images:
      source_path: /home/username1/nico/infra-controller-fork
      registry: nico-host-1:5000/nico
      tag: REPLACE_WITH_INFRA_CONTROLLER_GIT_SHA
      target: images-arm64
      builder_name: dante-nico-nico-host-1
      include_machine_a_tron: false

    deploy-nico-microk8s:
      install_if_missing: true
      channel: 1.32/stable
      kubeconfig_path: /home/username1/.kube/config
      insecure_registries:
        - nico-host-1:5000
      wait_timeout_seconds: 1800

    export-nico-kubeconfig:
      output_path: kubeconfig/nico-microk8s.yaml

    prepare-nico-lab-config:
      source_path: /home/username1/nico/infra-controller-fork
      output_path: /home/username1/nico/infra-controller-fork-dante-lab
      replace_existing: true
      site_name: nico-workspace-1-lab
      metallb_internal_range: 192.168.176.200-192.168.176.220
      metallb_external_range: 192.168.176.221-192.168.176.230
      lab_admin_cidr: 192.168.49.0/24
      lab_oob_cidr: 192.168.50.0/24
      schedulable_nodes: 1

    configure-nico:
      source_path: /home/username1/nico/infra-controller-fork-dante-lab

    deploy-nico-prerequisites:
      source_path: /home/username1/nico/infra-controller-fork-dante-lab
      environment:
        NICO_SKIP_DPF: "true"
        NICO_SKIP_RMS: "true"

    deploy-nico-core:
      values:
        global.image.repository: nico-host-1:5000/nico/nico
        global.image.tag: REPLACE_WITH_INFRA_CONTROLLER_GIT_SHA
        unbound.enabled: false
      timeout_seconds: 1800

    deploy-nico-rest:
      values:
        global.image.repository: nico-host-1:5000/nico
        global.image.tag: REPLACE_WITH_INFRA_CONTROLLER_GIT_SHA
      timeout_seconds: 1800

    deploy-nico-openapi:
      source_path: /home/username1/nico/infra-controller-fork

    deploy-nico-flow:
      timeout_seconds: 1800

    deploy-nico-site-agent:
      site_name: nico-workspace-1-lab
      organization: test-org
      timeout_seconds: 1800

    install-nico-vm-prereqs:
      working_directory: /home/username1/nico/vm

    deploy-nico-vms:
      working_directory: /home/username1/nico/vm
      infra_controller_path: /home/username1/nico/infra-controller-fork-dante-lab
      kubeconfig_path: /home/username1/.kube/config
      machines: 3
      force_inject: 1

    exercise-nico-machine-flow:
      working_directory: /home/username1/nico/vm
      source_path: /home/username1/nico/infra-controller-fork-dante-lab
      site_name: nico-workspace-1-lab

    diagnose-nico:
      tail_lines: 200
      follow_seconds: 0

    validate-nico:
      stability_seconds: 60
      api_validation_mode: lifecycle
      environment_type: simulator
      expected_machine_count: 3

    analyze-nico-run:
      title: NICo Workspace 1 Diagnostics

workflows:
  deploy-nico-microk8s:
    - deploy-nico

  # Fast repeat deployment for an already-published image tag: skip the image
  # build stage for this workflow only.
  deploy-nico-microk8s-cached:
    - name: deploy-nico
      config:
        build-nico-images:
          skip: true
```

Run it with the workflow runtime settings from the workspace YAML:

```bash
./src/dante/dante execute \
  --workspace /path/to/nico-workspace \
  --config dante.yaml \
  --workflow deploy-nico-microk8s
```

When DANTE runs in Docker, publish the Visualizer on host loopback only
(`-p 127.0.0.1:8888:8888`).

A workflow entry can override any part of the task configuration for that
workflow only, as the `deploy-nico-microk8s-cached` workflow does. More
complete variants are in `docs/examples/dsx/`:

| Example | Selection |
| --- | --- |
| [`dante-deploy-nico-microk8s.yaml`](https://github.com/NVIDIA/dante/blob/main/docs/examples/dsx/dante-deploy-nico-microk8s.yaml) | MicroK8s, VM lifecycle |
| [`dante-nico-microk8s.yaml`](https://github.com/NVIDIA/dante/blob/main/docs/examples/dsx/dante-nico-microk8s.yaml) | MicroK8s deploy followed by `destroy-nico` in one workspace |
| [`dante-nico-dpf.yaml`](https://github.com/NVIDIA/dante/blob/main/docs/examples/dsx/dante-nico-dpf.yaml) | `dpf_lifecycle.enabled: true` with the nested stage `dpf` blocks |
| [`dante-nico-vms.yaml`](https://github.com/NVIDIA/dante/blob/main/docs/examples/dsx/dante-nico-vms.yaml) | VM lifecycle with registration-only machine flow |

## Output

The task records one result, `deploy-nico`, with one field per stage, keyed by
the same names as the stage blocks (for example `build-nico-images` or
`deploy-nico-vms`). Repeated invocations in the same workflow retain earlier
outputs for stages that are skipped, not selected, or not reached; a stage that
produces a new result replaces its previous output. A stage field is empty
until that stage produces a result. Each stage result is the same structure
the former standalone task produced, as summarized in the stage descriptions
above. A separate run needs explicit stage inputs unless it restores the
earlier workflow results from a checkpoint.

`destroy-nico` reads this result when both tasks run in the same DANTE process,
for example to delete only the Expected Machines that
`exercise-nico-machine-flow` created and to include deployment evidence in its
run analysis.

In `dry-run` mode, each stage records its intended commands and a planned
result through the internal clients without changing the host or cluster.

## Optional source-build stages

`deploy-nico` can build VM artifacts and deploy RMS/StratumSIM inside one
invocation. All four stages are disabled by default. Existing standalone
tasks remain available for independent workflows.

| Stage | Position | Additional parameter | Default | Other parameters |
| --- | --- | --- | --- | --- |
| `build-nico-vm-images` | After `install-nico-vm-prereqs`, before DPF preparation | `enabled` (boolean) | `false` | [All VM image-build parameters](build-nico-vm-images.md) |
| `build-nico-vm-runtime` | After VM image builds, before DPF preparation | `enabled` (boolean) | `false` | [All runtime-build parameters](build-nico-vm-runtime.md) |
| `deploy-rms` | After cluster prerequisites, before NICo releases | `enabled` (boolean) | `false` | [All RMS parameters](deploy-rms.md) |
| `deploy-stratum-sim` | After RMS, before NICo releases | `enabled` (boolean) | `false` | [All StratumSIM parameters](deploy-stratum-sim.md) |

VM build stages require `dpf_lifecycle.enabled: true` and `vm_lifecycle: true`.
Each uses its own configuration; `local: false` selects the configured SSH
host and interprets paths there. Both VM stages must use the prepared VM
workspace. The RMS/StratumSIM stages use explicit image settings when supplied,
otherwise they consume `build-nico-simulator-images` results from earlier in
the same invocation. The services retain their existing `skip` settings.

Results are recorded under `deploy-nico` with the corresponding stage names.
A stage failure stops subsequent deployment stages; existing diagnostic and
analysis stages still follow their configured skip settings. Resume restarts
the task from its first enabled stage, without a special partial-success mode.

For example, given a configured DPF deployment and prepared source checkout:

```yaml
tasks:
  deploy-nico:
    dpf_lifecycle: {enabled: true}
    vm_lifecycle: true
    build-nico-vm-images:
      enabled: true
      local: false
      working_directory: /home/lab/nico/vm
      source_path: /home/lab/nico/infra-controller
      vm_binary_path: /home/lab/nico/vm/bin/vm
      scout_binary_path: /home/lab/nico/infra-controller/target-arm64-local/aarch64-unknown-linux-gnu/release/forge-scout
      registry: nvcr.io/0494871591892252/devtech-core
      image_tag: 956544eb66ab86b60df9452d9ec649a711f82304
      image_registry:
        repository: nvcr.io/0494871591892252/devtech-core
    build-nico-vm-runtime:
      enabled: true
      local: false
      working_directory: /home/lab/nico/vm
      image_registry:
        repository: nvcr.io/0494871591892252/devtech-core
workflows:
  deploy:
    - deploy-nico
```
