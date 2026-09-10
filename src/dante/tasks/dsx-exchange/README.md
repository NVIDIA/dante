<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# dsx-exchange task build guide

This directory contains the DANTE tasks that port
[`dsx-exchange`](https://github.com/NVIDIA/dsx-exchange)'s manual deployment
scripts into idempotent, live-verified Go tasks. Each task wraps its own
shell logic (from `pkg/dsx/eventbus` or `pkg/dsx/launchlayer`) against an
existing NICo/MicroK8s cluster over SSH, the same way the `tasks/dsx`
NICo tasks do.

There are two sets of tasks, run as two separate workflows in order:
first `deploy-dsx-exchange` (the NATS event-bus stack every other piece
depends on), then `deploy-launch-layer` (the Launch Layer CSC/DH
services, which assume event-bus is already up).

## Event-bus tasks (`deploy-dsx-exchange` workflow)

Deploys the shared NATS JetStream event bus: mTLS variant, OAuth2 +
NKey + mTLS `auth-callout` authorizer, `nack` (JetStream operator), and
`surveyor`, fronted by its own Envoy Gateway per tier (CSC and DH), with
DH leafnoding into CSC.

| Task | Purpose |
|---|---|
| [`bootstrap-event-bus-vault`](./bootstrap_event_bus_vault) | Enables Vault's PKI secrets engine and writes the Kubernetes auth roles event-bus's cert-manager Issuer, the Vault Secrets Operator, and the launch-layer Vault Agent Injector all depend on |
| [`apply-event-bus-cert-resources`](./apply_event_bus_cert_resources) | Applies the event-bus-{csc,dh} namespaces and their cert-manager Issuers/Certificates, backed by bootstrap-event-bus-vault's PKI role |
| [`seed-event-bus-ngc-creds`](./seed_event_bus_ngc_creds) | Seeds the real NGC API key into Vault and adds the private NGC Helm repo nats-event-bus is published to |
| [`generate-event-bus-nkeys`](./generate_event_bus_nkeys) | Generates NATS NKey material for both event-bus tiers and seeds it into Vault. **Not idempotent** -- see the task's `skip` config field; rotating keys requires redeploying both `nats-event-bus-{csc,dh}` releases immediately after |
| [`configure-event-bus-keycloak-realm`](./configure_event_bus_keycloak_realm) | Creates a dedicated Keycloak realm and client-credentials clients for event-bus's auth-callout to validate against, reusing NICo's own Keycloak instance |
| [`apply-event-bus-jetstream-crds`](./apply_event_bus_jetstream_crds) | Pulls the nats-event-bus chart and applies its nack subchart's JetStream CRDs directly, since helmfile/helm never install a subchart's own CRDs |
| [`deploy-event-bus`](./deploy_event_bus) | Installs or upgrades the six event-bus Helm releases (envoy-gateway, vault-secrets-operator, event-bus-resources-{csc,dh}, nats-event-bus-{csc,dh}) in dependency order |
| [`validate-event-bus`](./validate_event_bus) | Runs the full event-bus post-deploy check suite (pod readiness, JetStream stream health, Gateway routes, CSC↔DH leafnode federation, an OAuth2 auth + pub/sub round trip, NICo↔event-bus wiring, mTLS enforcement) and fails the task -- not just logs a warning -- if any check fails; this is the deploy's actual success signal |

## Launch Layer tasks (`deploy-launch-layer` workflow)

Deploys the shared CloudNativePG Postgres prerequisites, the DH-tier
`inventory` Helm release (`baremetal-instance-controller`,
`shard-allocation`, `shard-allocation-pool`, `compute-provisioning`,
`vpc-shard`), and the CSC-tier `csc` Helm release (`settings`,
`tenant-mgmt`, `vpc`, `compute-api`, `events`, `events-monitor`).
Requires `deploy-dsx-exchange` to have already run.

| Task | Purpose |
|---|---|
| [`deploy-cnpg-operator`](./deploy_cnpg_operator) | Installs or upgrades the shared CloudNativePG operator Helm release |
| [`deploy-cnpg-shared-cluster`](./deploy_cnpg_shared_cluster) | Installs or upgrades the shared CloudNativePG Postgres cluster backing shardAllocation and the CSC-tier services |
| [`apply-cnpg-resources`](./apply_cnpg_resources) | Seeds the `ll_shard_allocation` Postgres password into Vault and applies the namespaces/VaultAuth/VaultStaticSecret mirror the shared CNPG cluster needs |
| [`seed-launch-layer-dh-credentials`](./seed_launch_layer_dh_credentials) | Applies the Calico/nico-rest-api infra fixes and seeds the NGC creds, NICo serviceAuth, NATS serviceAuth, and SSH keypair the launchlayer-dh services need |
| [`apply-launch-layer-dh-resources`](./apply_launch_layer_dh_resources) | Applies the launchlayer-dh namespace, InventorySync CRD, VaultAuth ServiceAccounts, and NGC-pull/serviceAuth secrets the inventory Helm release needs |
| [`create-launchlayer-nats-streams`](./create_launchlayer_nats_streams) | Runs the real compute-api and vpc create-nats-streams.sh scripts against event-bus-csc as one-shot Pods |
| [`deploy-launch-layer-dh`](./deploy_launch_layer_dh) | Installs or upgrades the DH-tier "inventory" Helm release with the full layered values stack (inventory, baremetal-instance-controller, shard-allocation, shard-allocation-pool, compute-provisioning, vpc-shard) |
| [`fix-nico-vpc-vni-pool`](./fix_nico_vpc_vni_pool) | Fixes NICo's vpc-vni resource pool so it has `auto_assign=false` rows, required for VPC creation's explicit-VNI allocation |
| [`validate-launch-layer-dh`](./validate_launch_layer_dh) | Runs the full launchlayer-dh post-deploy check suite and fails the task if any check fails |
| [`seed-csc-db-credentials`](./seed_csc_db_credentials) | Seeds fresh random Postgres passwords for the five CSC-tier service roles into Vault |
| [`apply-csc-resources`](./apply_csc_resources) | Applies the launchlayer-csc namespace, VaultAuth ServiceAccounts, and the DB/NGC/NATS secrets the csc Helm release needs |
| [`deploy-launch-layer-csc`](./deploy_launch_layer_csc) | Installs or upgrades the CSC-tier "csc" Helm release (settings, tenant-mgmt, vpc, compute-api, events, events-monitor) |
| [`validate-launch-layer-csc`](./validate_launch_layer_csc) | Runs a post-deploy check suite for the launchlayer-csc release and fails the task if any check fails |

Out of scope for this port: scripts 24-26 and the hostinband/zero-DPU
segment fix, which are tracked separately and are not required for
either workflow above to succeed.

## Real infrastructure quirks found while building these tasks

A few of these tasks exist specifically to work around behavior
confirmed live against a real cluster, not just to port a script
1:1:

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
- **`nico-api` needs an explicit restart after `event-bus` is
  redeployed** to pick up a fresh NATS/auth-callout connection -- not
  automated here, since it's outside this port's own scope, but worth
  knowing if `deploy-event-bus` ever runs again against an already-live
  `nico-api`.
