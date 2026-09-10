<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# dsx-exchange task build guide

This directory contains the DANTE tasks that port
[`dsx-exchange`](https://github.com/NVIDIA/dsx-exchange)'s manual
deployment scripts for the shared NATS JetStream event bus into
idempotent, live-verified Go tasks. Each task wraps its own shell logic
(from `pkg/dsx/eventbus`) against an existing NICo/MicroK8s cluster over
SSH, the same way the `tasks/dsx` NICo tasks do.

The event bus is a prerequisite for `tasks/launch-layer`'s CSC/DH
services -- run `deploy-dsx-exchange` before `deploy-launch-layer`.

## Tasks (`deploy-dsx-exchange` workflow)

Deploys: mTLS variant NATS, OAuth2 + NKey + mTLS `auth-callout`
authorizer, `nack` (JetStream operator), and `surveyor`, fronted by its
own Envoy Gateway per tier (CSC and DH), with DH leafnoding into CSC.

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

## Real infrastructure quirks found while building these tasks

- **`nico-api` needs an explicit restart after `deploy-event-bus`
  redeploys** to pick up a fresh NATS/auth-callout connection -- its
  existing connection from before the redeploy doesn't self-heal within
  several minutes. Not automated here since it's outside this port's own
  scope, but worth knowing if `deploy-event-bus` ever runs again against
  an already-live `nico-api`.
- `bootstrap-event-bus-vault` writes the shared `vault-dgxc-dsx-auth`
  Kubernetes auth role that `tasks/launch-layer`'s tasks also depend on
  -- run this workflow first.
