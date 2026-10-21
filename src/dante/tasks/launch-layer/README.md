<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Launch Layer task build guide

This directory contains the DANTE tasks that port the Launch Layer
project's manual deployment scripts and Helm values into idempotent,
live-verified Go tasks. Each task wraps its own shell logic (from
`pkg/dsx/launchlayer`) against an existing NICo/MicroK8s cluster over
SSH, the same way the `tasks/dsx` NICo tasks do.

Launch Layer is a separate project from `tasks/dsx-exchange` (the NATS
event bus) -- it's the CSC/DH provisioning services that run on top of
that event bus. Run `deploy-dsx-exchange` before `deploy-launch-layer`;
the latter assumes the former is already up.

## Tasks (`deploy-launch-layer` workflow)

Deploys the shared CloudNativePG Postgres prerequisites, the DH-tier
`inventory` Helm release (`baremetal-instance-controller`,
`shard-allocation`, `compute-provisioning`,
`vpc-shard`), and the CSC-tier `csc` Helm release (`settings`,
`tenant-mgmt`, `vpc`, `compute-api`, `events`, `events-monitor`).

| Task | Purpose |
|---|---|
| [`deploy-cnpg-operator`](./deploy_cnpg_operator) | Installs or upgrades the shared CloudNativePG operator Helm release |
| [`deploy-cnpg-shared-cluster`](./deploy_cnpg_shared_cluster) | Installs or upgrades the shared CloudNativePG Postgres cluster backing shardAllocation and the CSC-tier services |
| [`apply-cnpg-resources`](./apply_cnpg_resources) | Seeds the `ll_shard_allocation` Postgres password into Vault and applies the namespaces/VaultAuth/VaultStaticSecret mirror the shared CNPG cluster needs |
| [`seed-launch-layer-dh-credentials`](./seed_launch_layer_dh_credentials) | Applies the Calico/nico-rest-api infra fixes and seeds the NGC creds, NICo serviceAuth, NATS serviceAuth, and SSH keypair the launchlayer-dh services need |
| [`apply-launch-layer-dh-resources`](./apply_launch_layer_dh_resources) | Applies the launchlayer-dh namespace, InventorySync CRD (using server-side apply), VaultAuth ServiceAccounts, and NGC-pull/serviceAuth secrets the inventory Helm release needs |
| [`create-launchlayer-nats-streams`](./create_launchlayer_nats_streams) | Runs the real compute-api, vpc and sg create-nats-streams.sh scripts against event-bus-csc as one-shot Pods (sg's KV bucket and streams are what sg-shard needs at startup) |
| [`deploy-launch-layer-dh`](./deploy_launch_layer_dh) | Installs or upgrades the DH-tier "inventory" Helm release with the full layered values stack (inventory, baremetal-instance-controller, shard-allocation, compute-provisioning, vpc-shard, and the VMaaS services virtual-instance-controller / vm-image-controller / vm-images / sg-shard from `values/vmaas-services.yaml`) |
| [`fix-nico-vpc-vni-pool`](./fix_nico_vpc_vni_pool) | Rewrites NICo's vpc-vni resource pool to the canonical ranges (LaunchLayer's whole `vni-range` as `auto_assign=false` rows, required for VPC creation's explicit-VNI allocation) and verifies the re-seeded pool |
| [`validate-launch-layer-dh`](./validate_launch_layer_dh) | Runs the full launchlayer-dh post-deploy check suite and fails the task if any check fails |
| [`seed-csc-db-credentials`](./seed_csc_db_credentials) | Seeds fresh random Postgres passwords for the six CSC-tier service roles (settings, tenant-mgmt, vpc, sg, compute-api, events) into Vault |
| [`apply-csc-resources`](./apply_csc_resources) | Applies the launchlayer-csc namespace, VaultAuth ServiceAccounts, and the DB/NGC/NATS secrets the csc Helm release needs |
| [`deploy-launch-layer-csc`](./deploy_launch_layer_csc) | Installs or upgrades the CSC-tier "csc" Helm release (settings, tenant-mgmt, vpc, sg, compute-api, events, events-monitor) |
| [`validate-launch-layer-csc`](./validate_launch_layer_csc) | Runs a post-deploy check suite for the launchlayer-csc release and fails the task if any check fails |
| [`apply-launch-layer-settings`](./apply_launch_layer_settings) | PATCHes the embedded settings bootstrap payload (host OS, VM and cluster-node profiles) into the running settings service through `settings-internal` and verifies it read back. Run after `deploy-launch-layer-csc` whenever `values/settings.yaml`'s payload changes: the chart's bootstrap Job only fires on first install |

Recommended order for the CSC tier: `enable-vault-agent-injector`,
`deploy-cnpg-operator`, `deploy-cnpg-shared-cluster`, `apply-cnpg-resources`,
`fix-nico-vpc-vni-pool`, `seed-csc-db-credentials`, `apply-csc-resources`,
`deploy-launch-layer-csc`, `apply-launch-layer-settings`,
`create-launchlayer-nats-streams`, `validate-launch-layer-csc`. On a fresh
install the chart's bootstrap Job and `apply-launch-layer-settings` seed the
same payload (the task is then a no-op verification); on an existing
install only the task carries payload changes into the service.

Out of scope for this port: scripts 24-26 and the hostinband/zero-DPU
segment fix, which are tracked separately and are not required for
`deploy-launch-layer` to succeed.

## CSC validation helper image

`validate-launch-layer-csc.helper_pod.image` selects the Postgres image used
by both temporary SQL validation Pods. Set `helper_pod.pull_secret_name`
to an existing image-pull Secret in `launchlayer-csc` when that image
requires authentication. The task verifies the Secret type before any
validation Pod starts; it does not create credentials or change service
accounts. Empty fields preserve `postgres:16-alpine` and the existing
credential behavior. The validation still checks live service readiness,
rendered Vault configuration, and real SQL connections.

```yaml
tasks:
  validate-launch-layer-csc:
    helper_pod:
      image: nvcr.io/example/team/postgres:16-alpine
      pull_secret_name: runtime-pulls
```

## DH validation helper images

`validate-launch-layer-dh` supports separate images for SQL and HTTP checks.
Both selections verify any configured pull Secret in `launchlayer-dh` before
starting a validation Pod. Images must contain `psql` and `curl`, respectively.

| Parameter | Default | Purpose |
| --- | --- | --- |
| `helper_pod.image` | `postgres:16-alpine` | SQL and migration checks |
| `helper_pod.pull_secret_name` | Empty | Existing namespace-local SQL image pull Secret |
| `http_helper_pod.image` | `curlimages/curl:8.10.1` | Live inventory HTTP check |
| `http_helper_pod.pull_secret_name` | Empty | Existing namespace-local HTTP image pull Secret |

```yaml
tasks:
  validate-launch-layer-dh:
    helper_pod:
      image: nvcr.io/example/team/postgres:16-alpine
      pull_secret_name: runtime-pulls
    http_helper_pod:
      image: nvcr.io/example/team/curl:8.10.1
      pull_secret_name: runtime-pulls
```

## Choosing the LaunchLayer version

Every release these tasks install (`csc` on the CSC tier, `inventory` on the
DH tier, and the same DH release again when `enable-vmaas-dh-services` turns
the VMaaS services on) comes from `dsx-ngc-ll/mono-launch-layer` at
`launchlayer.DefaultVersion` (v1.1.0-rc.11). Change it in one place:

```yaml
global:
  defaults:
    launch_layer_version: v1.1.35
```

`global.defaults` is inherited by every task config that has the key, so
`deploy-launch-layer-csc`, `deploy-launch-layer-dh` and
`enable-vmaas-dh-services` all move together. A task's own
`launch_layer_version` overrides the default for that task, and an explicit
`chart.ref` / `chart.version` overrides both (for a chart directory on the
station or a different repository). `enable-vmaas-dh-services` additionally
follows the chart `deploy-launch-layer-dh` resolved in the same run, so it
never downgrades a pinned release back to the default.

Every service image takes its tag from the chart's AppVersion; nothing is
pinned separately. The embedded values track one chart layout at a time:
from v1.1.0-rc.8 `shard-allocation` places from live inventory and
Kubernetes state, `shard-allocation-pool` and the allocator's `nodes`
table are retired (the chart refuses to render while any layered values
still carry a `shardAllocationPool` block), the allocator owns the
`ll_shard_allocation` migrations (`000005_live_placement` moves node
identity onto the reservation rows and drops `nodes`; rollback after it is
a database restore, not an image revert), and
baremetal-instance-controller reads the tenant kubeconfig from
`tenant-cluster.config_path`. Moving to another version means updating
these values to that chart's layout, bumping the default, and deploying
CSC and DH together. Re-check the version-coupled values noted below
(`cluster_node_profiles` shape, the `vm` node-pool key, the settings
payload) and image architectures on a bump: `mono-shard-allocation:v1.1.36`
was published for amd64 only.

## Real infrastructure quirks found while building these tasks

- **CNPG's managed-role reconciler doesn't watch `passwordSecret` for
  changes on its own.** `apply-cnpg-resources` and `apply-csc-resources`
  both explicitly annotate the `Cluster` object
  (`cnpg.io/reconciliationLoop=forced-<timestamp>`) after seeding a new
  password, then poll with a real `psql` connection before returning --
  a bare wait, without the annotation, never converges.
- **Two independent VaultStaticSecrets mirror the same password into two
  namespaces on separate sync schedules** (one CNPG's `Cluster` spec
  reads, one the app's Deployment/migrate Job reads). Both tasks wait for
  both copies to match before returning; waiting on only one let a
  deploy step race ahead against a still-stale mirror.
- **CNPG can re-apply a stale, cached password on its own periodic
  reconcile** well after a manual force-reconcile already fixed it.
  `deploy-launch-layer-dh` and `deploy-launch-layer-csc` re-run their
  corresponding `apply-*-resources` step immediately before every Helm
  attempt instead of trusting an earlier check.
- **Helm's default hook-delete-policy leaves a failed pre-upgrade hook
  Job in place.** Both deploy tasks clear all Jobs in the target
  namespace before every attempt, so a retry gets a genuinely fresh pod
  instead of re-observing the same already-failed one.
- **The NATS stream-creation Pods must use the live Keycloak client
  secret.** `create-launchlayer-nats-streams` used to read
  `launchlayer.secret` from the configure-event-bus-keycloak-realm
  directory; on a lab redeployed since, that file was a stale copy from an
  earlier realm (Keycloak answered 401, NATS "Authorization Violation").
  The task now reads the secret from
  `launchlayer-csc/csc-nats-streamcreate-credentials`, the Vault-materialized
  copy the running services authenticate with, and falls back to the file.
- **The settings chart's bootstrap Job is a post-install hook only.** A
  changed `settings.bootstrapJob.payloadYaml` reaches the rendered
  ConfigMap on `helm upgrade` but never the running service (seen live:
  profiles added to `values/settings.yaml` after the first install were
  invisible to every service). `apply-launch-layer-settings` converts the
  same payload the same way the Job does (YAML anchors resolved, then
  JSON) and PATCHes `settings-internal:8080/v1/settings`, which deep-
  merges, so re-running it is safe. `/readyz` is not on that router
  (404); the readiness probe is `/healthz`.
- **v1.1.34 reads `cluster_node_profiles`, not `join_cluster_settings`.**
  The bare-metal instance controller resolves a `compute-form:
  baremetal-node` instance type's `cluster-node-profile` selector against
  that section (`"<name>:<version>"` exact, `"<name>"` latest active) and
  runs its `install_script`/`pre_join_script` over SSH, each bounded by
  `cluster-node.ssh_command_timeout_seconds` (chart default 180 s; an
  install/pre-join timeout is a terminal FAILED). The NKE profile's
  pre-join wait for `/var/lib/nke/.reboot-complete` can take longer than
  that, so `values/baremetal-instance-controller.yaml` raises the timeout
  to 900 s and the wait itself is bounded at 840 s.

## Optional source image builds

The application deployment tasks accept `build_images: false` by default,
`gitlab_repo`, and `image_build` options. When enabled they clone and build on
the DANTE runner, stream the images to the target, push from the target to the
configured registry, and deploy with generated image values. See the
[source image build parameters and examples](../../../../docs/pages/docs/Tasks/dsx-source-image-builds.md).

## Modeled-DPF tenant networking

For a NICo deployment using the modeled-DPF VM provider, select the same
`tenant_network` configuration on `deploy-launch-layer-dh` and
`enable-vmaas-dh-services`. The default remains the existing `nico-local`
router. The modeled-DPF provider installs a real services VRF on the owned
ToR VM, retains its native ASN 65000 and six DPU links, and verifies all six
EVPN sessions. It connects the controller and PXE to the admin network and
adds return routes for the tenant site prefix. DPU HBN configuration remains
owned by NICo/DPF.

```yaml
tasks:
  deploy-launch-layer-dh:
    tenant_network: &dpf_tenant_network
      provider: modeled-dpf
      working_directory: /opt/dante/nico-vms
      controller_ip: 192.168.49.233
      gateway_ip: 192.168.49.254
  enable-vmaas-dh-services:
    tenant_network: *dpf_tenant_network
```

| `tenant_network` parameter | Default | Meaning |
| --- | --- | --- |
| `provider` | `nico-local` | `nico-local` or `modeled-dpf`; unknown providers fail. |
| `working_directory` | empty | Absolute NICo VM working directory on the target, required for modeled-DPF. |
| `controller_ip` | `192.168.49.233` | Controller address on the admin segment. |
| `gateway_ip` | `192.168.49.254` | ToR services gateway address on the admin segment. |
| `route_image` | effective `image_registry` reference for `nico-vm-router` | Image containing `sh` and `ip` for controller/PXE route init containers. |
| `route_pull_secret_name` | automatic DSX selection for NVCR when an effective `image_registry` API key is available; otherwise empty | Secret required in both `nico-system` and `launchlayer-dh`. Automatic selection creates or updates only Dante-owned `dante-dsx-registry` using the DSX key. Explicit other names remain caller-managed and must already be Docker config Secrets in both namespaces. |

Both DH tasks append the selected route credential to the PXE and rendered
controller pull-secret lists, preserving private VMaaS and caller-selected
credentials. The secret preflight runs before gateway changes. The private
`NGC_LAUNCHLAYER_API_KEY` is never used to create the DSX route credential.
For a caller-managed credential, set `route_pull_secret_name: route-registry`
under the same `tenant_network` block on both tasks and provision that secret
in both namespaces first. The controller post-renderer requires Python PyYAML,
already installed by the modeled-DPF prerequisites.

The provider implements the reference topology's admin subnet
`192.168.49.0/24`, PXE VIP `192.168.49.201`, tenant prefix
`7.243.100.0/25` and FNN service route targets. It rejects a different live
contract. Controller and gateway addresses must be distinct and in the
reserved 233–254 range, excluding host bridge 250. Kubernetes assignments
and live ARP responses are checked before changes.

The ToR requires FRR, iproute2, nftables and Python 3. New DPF stacks reserve
an admin NIC with MAC `52:54:00:30:00:fe`. An existing ARM ToR must be stopped
before attaching that NIC, then restarted; ARM managed NIC hotplug is not
supported. The task fails with this instruction instead of restarting VMs
implicitly. Gateway setup survives ToR boots and FRR restarts. It changes
only named guest network objects and retains the DPF PXE artifact init
container and its original cleanup snapshot.

## CloudNativePG image overrides

`deploy-cnpg-operator.values_files` and
`deploy-cnpg-shared-cluster.values_files` accept ordered lists of absolute
values-file paths already on the target host. Both default to an empty list.
They apply after the bundled values and retain the existing chart and
readiness behavior. Select the chart-supported operator/database image and
pull-secret fields in these files; a cached chart does not change runtime
image references.

| Parameter | Default | Meaning |
| --- | --- | --- |
| `deploy-cnpg-operator.values_files` | `[]` | Final operator Helm values files. |
| `deploy-cnpg-shared-cluster.values_files` | `[]` | Final shared-cluster Helm values files, including the generated database Pod image. |

```yaml
tasks:
  deploy-cnpg-operator:
    values_files: [/opt/dante/mirrors/cnpg-operator.yaml]
  deploy-cnpg-shared-cluster:
    values_files: [/opt/dante/mirrors/cnpg-shared-cluster.yaml]
```

### Temporary helper image overrides

`apply-cnpg-resources`, `apply-csc-resources`,
`create-launchlayer-nats-streams`, `deploy-launch-layer-dh`,
`deploy-launch-layer-csc`, and `enable-vmaas-dh-services` accept:

| Parameter | Default | Description |
| --- | --- | --- |
| `helper_pod.image` | Empty | Explicit image ref for credential-check or stream-creation Pods; empty retains `postgres:16-alpine` or `natsio/nats-box:latest`, respectively. |
| `helper_pod.pull_secret_name` | Empty | Existing image pull secret in the helper Pod namespace; empty retains Kubernetes service-account/default behavior. |

```yaml
tasks:
  apply-cnpg-resources:
    helper_pod:
      image: nvcr.io/0494871591892252/devtech-core/mirror-docker-io-library-postgres:16-alpine
      pull_secret_name: runtime-pulls
```

The DH credential helper uses `launchlayer-dh`; the CSC credential helper uses
`cnpg-shared`; NATS stream helpers use `event-bus-csc`. Mirror images must already
be published and each selected namespace must contain the named secret. Select
the same PostgreSQL helper options on the associated deployment tasks so retry
preflights use them too. These settings leave service accounts unchanged.

## Worker sandbox image from a verified OCI archive

`apply-launch-layer-settings.sandbox_image` optionally extends one existing
cluster-node profile. Prepare the archive from the selected registry image and
serve it from the existing NICo PXE artifact service before running the task.
The task verifies its checksum, OCI descriptors, exact image name, and selected
Linux architecture before changing settings. No registry credentials are
written into shared settings or worker cloud-init.

| Parameter under `sandbox_image` | Required when enabled | Purpose |
| --- | --- | --- |
| `cluster_node_profile` | Yes | Existing join profile, such as `nke-worker:1.0.0` |
| `image` | Yes | Exact full registry image with tag or digest, also named in the OCI archive |
| `architecture` | Yes | Worker architecture, `arm64` or `amd64` |
| `archive_url` | Yes | HTTP(S) URL without credentials, query, fragment, or redirects |
| `archive_sha256` | Yes | Lowercase SHA-256 of the exact archive bytes |

```yaml
tasks:
  apply-launch-layer-settings:
    sandbox_image:
      cluster_node_profile: nke-worker:1.0.0
      image: nvcr.io/0494871591892252/devtech-core/pause:3.10.2
      architecture: arm64
      archive_url: http://192.168.49.201:8080/public/blobs/internal/sandbox-images/ARCHIVE_SHA256/pause.oci.tar
      archive_sha256: ARCHIVE_SHA256
```

Replace `ARCHIVE_SHA256` with the prepared archive's actual checksum. The
archive must carry `org.opencontainers.image.ref.name` equal to `image`. For
example, an authenticated admin can export with
`skopeo copy --override-os linux --override-arch arm64 docker://IMAGE oci-archive:/path/pause.oci.tar:IMAGE`,
then compute `sha256sum /path/pause.oci.tar` and stage those bytes on the owned
PXE service. Archive publication and staging are explicit preparation steps;
the task does not fall back to pulling from another registry.

After the profile's existing cloud-init readiness wait, a new worker downloads
the same archive, verifies it again, imports it into containerd's `k8s.io`
namespace, and checks that CRI resolves the exact image. It changes only the
containerd sandbox setting and verifies the effective configuration before an
atomic file replacement. A failed restart restores the prior configuration
and fails the join preparation. A joined worker with a different sandbox
setting is rejected. Empty configuration preserves every original profile.

The admin and worker require Python 3.11 or newer. Workers also require
`containerd`, `ctr`, `crictl`, systemd, and passwordless sudo for the join
account unless it is already root. The existing controller SSH command timeout
must cover both the original cloud-init wait and archive import; select a
longer chart-supported `cluster-node.ssh_command_timeout_seconds` through the
CSC values file when required. Each archive is limited to 128 MiB.

### Modeled-DPF site fabric prefix

Set `tenant_network.site_prefix` to the canonical IPv4 CIDR of the selected
NICo site's ready provider IP block on both `deploy-launch-layer-dh` and
`enable-vmaas-dh-services`. The default remains `7.243.100.0/25` for existing
workspaces. The selected prefix controls the PXE and controller return routes,
ToR policy rule and guest-local NAT. Set the matching
`vpcShard.serviceConfig.service.clients.nico.site-prefix` in a final chart
`values_files` override, together with each service's actual site UUID/org.
These identifiers must be discovered again after resetting and recreating a site.

A prefix migration requires the same recorded ToR, admin network, image and
controller/gateway addresses, the exact owned PXE snapshot, and the reserved
routing rule matching the old or new recorded prefix. Unrelated policy rules
and the six native EVPN peers are retained. Conflicting state fails before
route mutation; an interrupted owned migration is retryable. Existing host
bootstrap or PXE transfers must finish before this task rolls the PXE pod.
