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
| [`apply-event-bus-jetstream-crds`](./apply_event_bus_jetstream_crds) | Pulls the nats-event-bus chart and applies its nack subchart's JetStream CRDs with server-side apply, since helmfile/helm never install a subchart's own CRDs |
| [`deploy-event-bus`](./deploy_event_bus) | Installs or upgrades the six event-bus Helm releases (envoy-gateway, vault-secrets-operator, event-bus-resources-{csc,dh}, nats-event-bus-{csc,dh}) in dependency order |
| [`wire-nico-event-bus`](./wire_nico_event_bus) | Connects NICo itself to the bus: NICo Core's `[dsx_exchange_event_bus]` publisher (`NICO.v1.machine.*.state`, `BMS.v1.NICO.>`) is off unless configured. Reads the `carbide-event-bus` client's secret from the Keycloak realm, seeds it into Vault (`kv/components/nico/event-bus-credentials`), syncs it into `nico-system` through a `VaultStaticSecret` in the credential shape nico-api parses, and `helm upgrade --reuse-values` the NICo release with `nico-api.dsxExchangeEventBusConfig` pointed at the CSC MQTT listener with OAuth2 client credentials; proves it by the auth-callout authorizing the client. Idempotent; `deploy-nico-core` carries the wiring through later NICo upgrades |
| [`validate-event-bus`](./validate_event_bus) | Runs the full event-bus post-deploy check suite (pod readiness, JetStream stream health, Gateway routes, CSC↔DH leafnode federation, an OAuth2 auth + pub/sub round trip, NICo↔event-bus wiring, mTLS enforcement) and fails the task -- not just logs a warning -- if any check fails; this is the deploy's actual success signal |

For a fresh cluster, NICo's initialized Vault and cert-manager must already be
ready. Run `bootstrap-event-bus-vault`, `seed-event-bus-ngc-creds`,
`generate-event-bus-nkeys`, and `apply-event-bus-jetstream-crds` before
`deploy-event-bus`. The deployment installs Vault Secrets Operator, waits for
the VaultAuth and VaultStaticSecret CRDs to be established, then applies the
VaultAuth and waits for the TLS certificates before installing the dependent
resource and NATS releases. A failed CRD or certificate check stops deployment.
The separate `apply-event-bus-cert-resources` task remains an idempotent way to
reconcile these resources after deployment.

## Real infrastructure quirks found while building these tasks

- **`nico-api` needs an explicit restart after `deploy-event-bus`
  redeploys** to pick up a fresh NATS/auth-callout connection -- its
  existing connection from before the redeploy doesn't self-heal within
  several minutes. Re-running `wire-nico-event-bus` after `deploy-event-bus`
  (the workflow order) covers it: when its configuration is already in
  place it still waits for the auth-callout to authorize NICo, and a
  changed credential rolls nico-api through the `VaultStaticSecret`'s
  `rolloutRestartTargets`.
- **NICo's bus wiring used to live outside dante** (the manual
  `07-wire-nico-event-bus.sh`), so a `deploy-nico-core` redeploy dropped it
  and NICo stopped publishing while `validate-event-bus` kept failing its
  NICo check. `wire-nico-event-bus` owns it now and `deploy-nico-core`
  preserves `nico-api.dsxExchangeEventBusConfig` / `extraEnv` from the live
  release when the credential Secret exists.
- **Wiring must retain modeled-DPF's PXE `Recreate` strategy.** The wiring
  upgrade preserves `spec.strategy` for existing Deployments owned by the
  selected Helm release, using a scoped post-renderer. It checks release
  revision, Deployment UID, Helm ownership, and the captured strategy before
  rendering, and fails if those inputs change. Other resources, new Deployments,
  and Pod templates remain chart-generated. This requires Python 3 with PyYAML
  on the target, already installed by the NICo prerequisites. The two managed
  event-bus environment entries are merged by name into the release's effective
  `nico-api.extraEnv`; unrelated environment entries, including credential
  `valueFrom` references, are retained. Temporary Helm values stay private and
  are removed on exit.
- `bootstrap-event-bus-vault` writes the shared `vault-dgxc-dsx-auth`
  Kubernetes auth role that `tasks/launch-layer`'s tasks also depend on
  -- run this workflow first.

## Optional source image builds

The application deployment tasks accept `build_images: false` by default,
`gitlab_repo`, and `image_build` options. When enabled they clone and build on
the DANTE runner, stream the images to the target, push from the target to the
configured registry, and deploy with generated image values. See the
[source image build parameters and examples](../../../../docs/pages/docs/Tasks/dsx-source-image-builds.md).

### Validation helper image

`validate-event-bus` accepts the following options for its temporary OAuth/NATS
validation Pod in `event-bus-csc`:

| Parameter | Default | Description |
| --- | --- | --- |
| `helper_pod.image` | Empty (`natsio/nats-box:0.14.5`) | Explicit tagged or digest-pinned NATS helper image, including a previously published mirror. |
| `helper_pod.pull_secret_name` | Empty | Existing image pull secret in `event-bus-csc`; empty retains Kubernetes service-account/default credential behavior. |

```yaml
tasks:
  validate-event-bus:
    helper_pod:
      image: nvcr.io/0494871591892252/devtech-core/mirror-docker-io-natsio-nats-box:0.14.5
      pull_secret_name: runtime-pulls
```

Create the selected secret and publish/verify the selected image before running
validation. The helper settings do not change the application releases, their
service accounts, or the existing validation success criteria.
