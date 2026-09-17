<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# NICo workflow build and deployment guide

This directory contains the DANTE tasks for acquiring, configuring, deploying,
and validating NVIDIA Infra Controller (NICo). NICo is built and deployed from the
unified [`NVIDIA/infra-controller`](https://github.com/NVIDIA/infra-controller)
repository. The older `infra-controller-core` and `infra-controller-rest`
repositories are historical references and are not separate DANTE deployment
inputs.

The DANTE tasks cover the build host, shared registry, NICo image publication,
K3s node installation, explicit non-high-availability lab configuration,
deployment, validation, and guarded cleanup. Each phase is independently
usable so it can produce its own timing, logs, and report.

## Current DANTE tasks

| Task | Purpose |
|---|---|
| [`checkout-nico-source`](./checkout_nico_source) | Clone or update a configured unified NICo repository at a pinned revision |
| [`validate-nico-build-host`](./validate_nico_build_host) | Check Linux, architecture, checkout contents, tools, and free disk |
| [`deploy-nico-registry`](./deploy_nico_registry) | Create or start a persistent lab OCI registry |
| [`validate-nico-registry`](./validate_nico_registry) | Probe the registry and require selected image manifests |
| [`build-nico-images`](./build_nico_images) | Run `make images` or `make images-all`, publish images, create the Core alias, and build machine-a-tron by default |
| [`configure-nico-registry-trust`](./configure_nico_registry_trust) | Install the K3s registry configuration on the current node |
| [`deploy-nico-k3s`](./deploy_nico_k3s) | Install the current host as a K3s server or agent |
| [`deploy-nico-microk8s`](./deploy_nico_microk8s) | Install or reconcile a single-node MicroK8s cluster on the Spark |
| [`install-nico-vm-prereqs`](./install_nico_vm_prereqs) | Install apt-based VM hosting dependencies, stream DANTE's bundled `vm` executable, enable owned user lingering, configure homogeneous ARM KVM affinity and refreshed daemon group access, then validate with `vm doctor` |
| [`deploy-nico-vms`](./deploy_nico_vms) | Create `M` managed-host groups as `4M` VMs on `M+2` networks, directly register the first `N`, attach NICo, and reserve the rest for full lifecycle onboarding |
| [`recreate-nico-hosts`](./recreate_nico_hosts) | Recreate selected managed-host guests (default: all) from the current `deploy-nico-vms` inputs after a recreate-class host change such as `nested_virtualization`; DPUs, BMCs, networks and NICo attachment stay up, the hosts lose their disks and re-enter NICo through PXE, and the deploy markers are refreshed so `deploy-nico-vms` stays idempotent |
| [`exercise-nico-machine-flow`](./exercise_nico_machine_flow) | Reconcile credentials and fully onboard VM groups `N+1..M`, then prove one NICo power action by boot ID and poll an asynchronous Machine validation |
| [`deregister-nico-machines`](./deregister_nico_machines) | Delete selected or explicitly all Expected Machines from one NICo Site without changing the VM stack, Multus, or control plane |
| [`export-nico-kubeconfig`](./export_nico_kubeconfig) | Export a Lens-compatible kubeconfig under the current run report |
| [`prepare-nico-lab-config`](./prepare_nico_lab_config) | Generate a detached, explicit non-HA two-node lab worktree |
| [`configure-nico`](./configure_nico) | Validate the unified checkout and resolve configuration paths |
| [`deploy-nico-prerequisites`](./deploy_nico_prerequisites) | Deploy or reuse storage, PostgreSQL, MetalLB, PKI, Vault, and External Secrets |
| [`deploy-nico-core`](./deploy_nico_core) | Install or upgrade the NICo Core Helm release |
| [`deploy-nico-rest`](./deploy_nico_rest) | Bootstrap dependencies and install or upgrade NICo REST |
| [`deploy-nico-openapi`](./deploy_nico_openapi) | Serve the NICo REST OpenAPI specification with stateless browser mocks through Swagger UI and an SSH forward |
| [`deploy-nico-flow`](./deploy_nico_flow) | Prepare dependencies and install or upgrade NICo Flow |
| [`deploy-nico-site-agent`](./deploy_nico_site_agent) | Prepare site identity and install or upgrade the REST site-agent |
| [`nico-add-machine-a-tron-instance`](./nico_add_machine_a_tron_instance) | Add a configurable fleet of machine-a-tron simulated hosts to NICo |
| [`validate-nico`](./validate_nico) | Run the upstream health check, exact DSX-managed readiness gates, and optional authenticated read-only NICo API validation |
| [`validate-nico-hardware`](./validate_nico_hardware) | Measure explicit BMC, Redfish, DHCP, PXE, or DPU network gates |
| [`diagnose-nico`](./diagnose_nico) | Capture logs, Kubernetes state, versions, Helm releases, runtime images, and configuration hashes |
| [`analyze-nico-run`](./analyze_nico_run) | Render lifecycle, inventory, and exact-readiness evidence for the Visualizer Analysis tab |
| [`destroy-nico-lab`](./destroy_nico_lab) | Perform explicitly confirmed NICo, K3s, registry, and worktree cleanup |
| [`destroy-nico-machine-a-tron`](./destroy_nico_machine_a_tron) | Run the simulation-only Machine-a-Tron release, inventory, DPF, Core configuration, and credential cleanup |
| [`destroy-nico-microk8s`](./destroy_nico_microk8s) | Reset or remove the Spark MicroK8s installation |
| [`destroy-nico-vms`](./destroy_nico_vms) | Optionally delete Expected Machines created by the Machine flow, restore NICo Multus state, withdraw networks, destroy the managed-host VM stack, and remove its daemon and workspace |
| [`uninstall-nico-vm-prereqs`](./uninstall_nico_vm_prereqs) | Remove any remaining user daemon, task-specific VM apt dependencies, DANTE-owned host policy, and VM workspace |
| [`destroy-nico-openapi`](./destroy_nico_openapi) | Remove the DANTE-owned NICo Swagger UI container and staged mock assets |

The matching task documentation is under
[`docs/pages/docs/Tasks`](../../../../docs/pages/docs/Tasks). The canonical
deploy, destroy, and combined MicroK8s Spark templates are under
[`docs/examples/dsx`](../../../../docs/examples/dsx).

## Build scope

The supported top-level build has two scopes:

| Command | Output |
|---|---|
| `make images` | The 11-image deployable Core and REST stack |
| `make images-all` | The deployable stack plus machine-validation and x86_64/aarch64 boot artifacts |

`make images` publishes:

- `nico`
- `nico-rest-api`
- `nico-rest-workflow`
- `nico-rest-site-manager`
- `nico-rest-site-agent`
- `nico-rest-db`
- `nico-rest-cert-manager`
- `nico-flow`
- `nico-psm`
- `nico-nsm`
- `nico-mcp`

`make images-all` additionally publishes:

- `machine-validation`
- `boot-artifacts-x86_64`
- `boot-artifacts-aarch64`

Neither upstream target publishes the `machine-a-tron` simulator, so DANTE
builds it from `crates/machine-a-tron/Dockerfile` by default with the shared
registry, tag, and Buildx builder. The simulator always targets `linux/amd64`,
and the resulting shared build result is consumed by
`nico-add-machine-a-tron-instance`. Set
`build-nico-images.include_machine_a_tron: false` to omit it explicitly.

Use `make images` for initial Kubernetes control-plane deployment. Use
`make images-all` when validating machine discovery, Preboot Execution
Environment (PXE), machine validation, or Data Processing Unit (DPU) boot
workflows. The boot-artifact images must also be configured in the NICo Core
site values; building them does not enable them automatically.

## External access requirements

The supported top-level build does not require NVIDIA employee network access,
NVIDIA VPN, `gitlab-master.nvidia.com`, or `urm.nvidia.com`.

It does require public internet access to resources including:

- GitHub repositories and Git submodules
- crates.io and public Go modules
- Docker Hub base images
- public `nvcr.io/nvidia/...` images
- public NVIDIA NGC and DOCA endpoints
- `developer.download.nvidia.com`
- public Ubuntu repositories
- public BlueField downloads from `content.mellanox.com`

A public NGC artifact may require a customer-accessible NGC credential. That is
different from requiring NVIDIA employee access. Credentials are also required
for the destination registry when it does not permit anonymous pushes.

Some legacy development files in `infra-controller` still contain private URM
defaults. Do not use those older entrypoints for this workflow. The supported
public entrypoints are the top-level `make images` and `make images-all`
targets. The SA-enabled boot-artifact targets used by `make images-all` omit
NVIDIA-internal `nvinit`, private certificate-authority, and optional
proprietary extras injection.

## Build-host requirements

The supported full build host is an apt-based Linux system, with Ubuntu 24.04
recommended and at least 150 GB of free disk space.

The full build uses Linux-specific facilities and tooling:

- Docker Buildx and Linux `binfmt_misc` cross-architecture support
- Linux namespaces and user-namespace configuration
- mkosi, mounts, and bootable operating-system image generation
- systemd boot tooling and `systemd-ukify`
- Linux development packages for IPMI, udev, Kea, TPM, and related services

The service-only `make images` target may work through Docker Desktop on macOS,
because its compilation happens inside Linux builder containers. That path is
not currently supported or validated upstream. `make images-all`, PXE
artifacts, and DPU BlueField Bundle (BFB) artifacts require a Linux build host.

DGX Spark runs an ARM64 Ubuntu-based operating system and is a reasonable build
host. `build-nico-images` detects the remote SSH target with `uname -m` and
selects `IMAGE_ARCHES=arm64` on a Spark or `IMAGE_ARCHES=amd64` on an x86_64
host, avoiding cross-architecture emulation for the initial Core and REST
service build. The complete
`images-all` hardware-lifecycle scope still requires both architectures because
its machine-validation and boot artifacts may execute on managed hosts whose
architecture differs from the Kubernetes control plane.

## Step 1: acquire the source and prepare the build host

Use `checkout-nico-source` to clone a configured repository and revision, or
clone the unified source manually. Run these commands on the Ubuntu build host
when preparing it manually:

```bash
git clone https://github.com/NVIDIA/infra-controller.git
cd infra-controller
make bootstrap
```

`make bootstrap` installs the documented system packages, Rust toolchain,
Docker, Buildx, cross-architecture emulation, cargo tooling, and the pinned
mkosi and iPXE submodules.

Reboot or log out and back in after bootstrap so Docker group membership and
the host configuration take effect.

## Step 2: select a shared registry and immutable tag

Choose a registry address that every Kubernetes node can reach. Do not use
`localhost:5000` for a multi-host cluster: `localhost` refers to a different
host from each node.

```bash
export NICO_BUILD_REGISTRY=registry.example.com/team/nico
export NICO_BUILD_TAG="$(git describe --tags --always)"
export NICO_BUILD_REGISTRY_HOST="${NICO_BUILD_REGISTRY%%/*}"

docker login "${NICO_BUILD_REGISTRY_HOST}"
```

For a two-DGX-Spark lab, a registry hosted on the first Spark is acceptable:

```text
spark1.example:5000
```

Prefer Transport Layer Security (TLS) with a certificate authority trusted by
both hosts. If an HTTP registry is used for an isolated lab, configure the
container runtime on every Kubernetes node to trust that endpoint explicitly.
Use persistent registry storage so a host or container restart does not discard
the images.

## Step 3: build and push the deployable stack

From the root of the unified `infra-controller` checkout:

```bash
make images \
  IMAGE_ARCHES=arm64 \
  IMAGE_REGISTRY="${NICO_BUILD_REGISTRY}" \
  IMAGE_TAG="${NICO_BUILD_TAG}"
```

For a release build that supports both platforms, omit `IMAGE_ARCHES`; its
default is `amd64 arm64`. The Makefile builds each selected architecture
separately and then creates the bare image tag. This prevents an AMD64 builder
stage from being reused accidentally in an ARM64 image.

For complete hardware-lifecycle artifacts:

```bash
make images-all \
  IMAGE_REGISTRY="${NICO_BUILD_REGISTRY}" \
  IMAGE_TAG="${NICO_BUILD_TAG}"
```

Treat the full boot-artifact build as a separate validation milestone on DGX
Spark. The mkosi, x86_64 emulation, BlueField, and DPU artifact paths are
substantially heavier than the Core and REST service build.

## Step 4: verify the published images

Verify the deployable image manifests before modifying the cluster:

```bash
images=(
  nico
  nico-rest-api nico-rest-workflow nico-rest-site-manager
  nico-rest-site-agent nico-rest-db nico-rest-cert-manager
  nico-flow nico-psm nico-nsm nico-mcp
)

for image in "${images[@]}"; do
  docker buildx imagetools inspect \
    "${NICO_BUILD_REGISTRY}/${image}:${NICO_BUILD_TAG}" >/dev/null || exit 1
  printf 'PASS: %s\n' "${image}"
done
```

When `make images-all` was used, also verify:

```text
machine-validation
boot-artifacts-x86_64
boot-artifacts-aarch64
```

For a multi-architecture publication, inspect the raw manifest and confirm that
both `linux/amd64` and `linux/arm64` are present. Before deploying, test a pull
from every Kubernetes host, not only from the build host.

## Step 6: create the Kubernetes cluster

MicroK8s runs directly on the selected Spark. The Spark 1 lab workflow owns the
single-node installation, its containerd configuration, addons, kubeconfig,
and cleanup lifecycle.

After MicroK8s is ready, export a local Lens-compatible kubeconfig through
DANTE:

```yaml
tasks:
  export-nico-kubeconfig:
    output_path: kubeconfig/nico-microk8s.yaml

workflows:
  export-workspace-kubeconfig: [export-nico-kubeconfig]
```

The output path is relative to the current `reports/<run-id>/` directory. The
task captures credential-bearing output without streaming it to the report and
writes the file with `0600` permissions.

For two physical Sparks, join MicroK8s nodes or use K3s or kubeadm:

```text
DGX Spark 1
├── DANTE
├── shared container registry
└── MicroK8s control-plane and schedulable worker

DGX Spark 2
└── Optional MicroK8s worker
```

The current NICo preflight requires at least three schedulable nodes because
the default deployment uses three Vault Raft members and three
PostgreSQL/Patroni instances.

For a development lab, choose one of these approaches:

1. Create three logical Kubernetes nodes across the two physical Sparks. This
   satisfies scheduling but does not provide true three-host availability.
2. Create and clearly label a non-HA lab profile with reduced Vault and
   PostgreSQL replica counts, and parameterize the upstream preflight minimum.

Do not silently bypass the preflight check. A two-node deployment using
three-member defaults must be treated as an unsupported topology.

For a two-node lab, use MetalLB Layer 2 advertisement when both Sparks share the
same Layer 2 network. Use Border Gateway Protocol (BGP) only when the lab
network and top-of-rack routing are intentionally configured for it.

The default local-path storage is node-local and is not replicated between the
Sparks. It is acceptable for a disposable lab, but losing a host can also lose
its bound Vault or PostgreSQL data.

## Step 7: configure the NICo site

Create site-specific copies of the upstream configuration instead of deploying
the checked-in placeholders unchanged.

At minimum, review:

| File | Required configuration |
|---|---|
| `helm-prereqs/values.yaml` | Site name, prerequisite storage, replica, and resource settings |
| `helm-prereqs/values/nico-core.yaml` | API hostname, site identity, network pools, VLANs, VIPs, DHCP, DNS, NTP, PXE, and certificate names |
| `helm-prereqs/values/metallb-config.yaml` | Address pools and Layer 2 or BGP advertisement |
| `helm-prereqs/values/nico-rest.yaml` | REST and identity-provider configuration |
| `helm-prereqs/values/nico-site-agent.yaml` | Site-agent database and production-mode configuration |

For hardware bring-up, configure the boot-artifact containers under the Core
PXE values and provide working out-of-band networking. A Kubernetes deployment
can be healthy while DPU discovery still fails because DNS, Network Time
Protocol (NTP), DHCP, PXE, Baseboard Management Controller (BMC), or physical
network access is incomplete.

## Step 8: run the upstream installer manually

Export the target cluster and image coordinates:

```bash
export KUBECONFIG=/path/to/kubeconfig
export NICO_IMAGE_REGISTRY="${NICO_BUILD_REGISTRY}"
export NICO_CORE_IMAGE_TAG="${NICO_BUILD_TAG}"
export NICO_REST_IMAGE_TAG="${NICO_BUILD_TAG}"
```

For an authenticated registry:

```bash
export REGISTRY_PULL_USERNAME='your-registry-user'
export REGISTRY_PULL_SECRET='your-raw-registry-password-or-token'
```

`REGISTRY_PULL_SECRET` must contain the raw credential, not a path to a Docker
configuration file.

Run preflight before making cluster changes:

```bash
bash helm-prereqs/preflight.sh
```

Install the unified stack:

```bash
bash helm-prereqs/setup.sh -y
```

Validate it:

```bash
bash helm-prereqs/health-check.sh
```

The installer also deploys third-party prerequisites such as PostgreSQL,
MetalLB, cert-manager, Vault, External Secrets, Keycloak, and Temporal. For an
air-gapped deployment, mirror their images and Helm charts separately.

## Step 9: deploy with DANTE

Generate the canonical MicroK8s workspace with the bundled
`generate-nico-microk8s-workspace` skill, or copy the checked-in
templates:

```bash
mkdir -p /path/to/nico-workspace
cp docs/examples/dsx/dante-{deploy-,destroy-,}nico-microk8s.yaml /path/to/nico-workspace/
```

The workspace must keep those three names and must not create a second
`dante.yaml` alias. Replace every `REPLACE_WITH_...` value, set
`global.exec_mode` to `standard`, and use the unified checkout as the source
root:

```yaml
global:
  environment: microk8s
  exec_mode: standard
  block_on_exit: always
  visualizer:
    enabled: true
    host: 0.0.0.0
    port: 8888

k8s:
  kubeconfig_path: /path/to/kubeconfig

tasks:
  configure-nico:
    source_path: /path/to/infra-controller
```

Omit `config_directory` to use
`<source_path>/helm-prereqs/values`. When an alternate configuration directory
is needed, use an absolute path; DANTE normalizes path-tagged configuration
fields relative to the workspace before the NICo client receives them.

Set `deploy-nico-prerequisites.manage` to `true` when DANTE should install the
prerequisite stack. Leave it `false` only when the target cluster already has
the required DSX-managed prerequisites.

Run the canonical deployment workflow. Stable execution and Visualizer
behavior comes from the selected YAML; the Docker command only supplies host
credentials, mounts, and port publication:

```bash
WORKSPACE=/path/to/nico-workspace

docker run --rm -it \
  --name dante-local-run \
  --env-file "$WORKSPACE/.env" \
  -p 127.0.0.1:8888:8888 \
  --mount type=bind,source="$WORKSPACE",target=/workspace \
  dante-local-run:latest \
  execute --workspace /workspace \
  --config dante-deploy-nico-microk8s.yaml \
  --workflow deploy-nico-microk8s
```

If that workflow fails or is interrupted, keep the same workspace and resume
the latest compatible incomplete run. DANTE restores the successful boundary
checkpoint and keeps the original report ID:

```bash
docker run --rm -it \
  --name dante-local-run \
  --env-file "$WORKSPACE/.env" \
  -p 127.0.0.1:8888:8888 \
  --mount type=bind,source="$WORKSPACE",target=/workspace \
  dante-local-run:latest \
  execute --workspace /workspace \
  --config dante-deploy-nico-microk8s.yaml \
  --workflow deploy-nico-microk8s \
  --resume
```

Use `--resume-report <run-id> --resume-from deploy-nico-vms` to select an exact
report and rewind to that task. Repeated task names use a one-based occurrence,
for example `deploy-nico-vms#2`. DANTE restores prior task results and history;
the selected NICo task is responsible for safely repeating any work it already
performed.

For a local DANTE dry run, use a validation copy of the selected config and put
the dry-run settings in that YAML:

```yaml
global:
  exec_mode: dry-run
  block_on_exit: always
tofu:
  iac_directory: /iac
```

Dry-run success proves configuration rendering and command planning; it does
not prove registry access, Kubernetes scheduling, NICo API behavior, or
hardware lifecycle operation.

## Validation boundaries

The current `validate-nico` task runs the upstream Kubernetes health check,
evaluates namespace stability, and applies exact rollout-generation, replica,
DaemonSet, and Service-endpoint gates to the complete DSX-managed NICo runtime
and prerequisite list. Kubernetes-owned `kube-system` internals remain the
responsibility of MicroK8s readiness and the upstream health check; they are
not duplicated in DANTE's exact resource list. This validates deployment
health, not the complete bare-metal lifecycle.

Complete lab validation should eventually include:

- pulling every NICo image from each Kubernetes node
- NICo Core and REST API readiness
- site-agent registration and Core gRPC connectivity
- API authentication and a basic API request sequence
- BMC/IPMI or Redfish connectivity
- DPU discovery and isolation behavior
- DHCP and PXE handshakes
- boot-artifact retrieval
- machine discovery, provisioning, and recycle

Keep deployment-health success distinct from end-to-end hardware lifecycle
success in DANTE reports.

## Spark execution and reports

Run `deploy-nico-k3s` and `configure-nico-registry-trust` once on each Spark,
using `role: server` on Spark 1 and `role: agent` on Spark 2. The other build
and registry tasks normally run on Spark 1.

The canonical workspace defines complete deploy, destroy, and combined
workflows. DANTE
creates `reports/<timestamp>-<suffix>/` under the workspace for each invocation.
The live Visualizer shows task lifecycle duration and streams command output;
the generated `report.json`, `log.json`, and `stats.json` preserve the same run
for later viewing. With `block_on_exit: always`, the workflow container keeps
the live Visualizer available after completion until the operator presses
`Ctrl+C`; Docker then removes it because the command uses `--rm`.

The task implementation uses the internal `pkg/dsx/nico_lab` client for Docker,
Make, K3s, filesystem, HTTP, and network operations. Dry-run mode records
planned external commands without executing them.
