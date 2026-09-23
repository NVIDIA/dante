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
| [`apply-launch-layer-dh-resources`](./apply_launch_layer_dh_resources) | Applies the launchlayer-dh namespace, InventorySync CRD, VaultAuth ServiceAccounts, and NGC-pull/serviceAuth secrets the inventory Helm release needs |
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
