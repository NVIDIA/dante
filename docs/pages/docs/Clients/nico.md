<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# NICo Client

## Overview

The internal NICo client provides dry-run-aware operations used by the DSX NICo tasks. It validates a unified `infra-controller` checkout, runs the upstream common-prerequisite and machine-a-tron install and cleanup contracts, gates Core startup on a service-routed writable PostgreSQL primary, reproduces the ordered REST, Flow, and site-agent bootstrap boundaries, installs or upgrades independently packaged Helm releases, populates and removes deterministic demo data across the NICo domain databases, and returns structured component readiness and deployment-inventory results. Its lifecycle HTTP client also authenticates through Keycloak, exercises live NICo APIs, and records secret-free validation evidence.

Task code does not invoke `helm`, `kubectl`, or NICo shell entrypoints directly. Standard execution uses DANTE's existing Helm, Kubernetes, and command clients; dry-run execution records actions without changing the cluster.

`Client.DeployPrerequisites` invokes NICo's `helm-prereqs/setup.sh`; for remote
workflows the SSH client executes it on the target. That script calls Helmfile,
which invokes Helm independently of DANTE's `pkg/helm` client. For this path,
the NICo client supplies a temporary wrapper through Helmfile's
[`HELMFILE_HELM_BINARY`](https://helmfile.readthedocs.io/en/latest/cli/) setting.
It retries only bare HTTP `.tgz` chart-download errors with status 429, 500, 502,
503, or 504, before Helm applies the release. Defaults are three total attempts
with 5- and 10-second delays, configurable through `ChartDownloadAttempts` and
`ChartDownloadRetryDelay` on `PrerequisitesRequest` and the corresponding
[`deploy-nico.deploy-nico-prerequisites` task YAML parameters](../Tasks/deploy-nico.md#deploy-nico-prerequisites). Setting attempts
to one disables retries. Hook, API, readiness, TLS, and other HTTP failures stop
immediately. The installer and earlier releases are not replayed. Both local
and remote execution use the same wrapper; dry-run records it through the
command/SSH clients without execution.

## Runtime image mirrors

NICo deployment stages consume optional `global.runtime_images` selections.
An empty mapping preserves the upstream image references and installation path.
Configured mappings replace exact image references, including Docker Hub short
names, before Helm or kubectl applies the desired resources. Ordinary Pods,
init containers, Temporal dependencies, embedded local-path helper Pods, and
NICo bootstrap manifests use the same mapping. Helm hooks are transformed in a
private temporary chart copy because Helm excludes hooks from post-rendering.
An existing post-renderer still runs before runtime image selection. Original
source checkouts and cached charts are unchanged.

| Parameter | Required when configured | Description |
| --- | --- | --- |
| `global.runtime_images.images` | Yes | Map of source image references to destination references with explicit tags or digests. Unlisted images retain their original references. |
| `global.runtime_images.architecture` | Yes | Target Kubernetes node architecture, `arm64` or `amd64`. Image publication must provide this architecture. |
| `global.runtime_images.pull_secret_name` | Yes | Existing registry pull Secret in every affected namespace, including namespaces containing install hooks. |

```yaml
global:
  runtime_images:
    architecture: arm64
    pull_secret_name: runtime-registry
    images:
      docker.io/library/adminer:4.8.1: nvcr.io/your-org/your-team/adminer:4.8.1-arm64
      docker.io/library/busybox:latest: nvcr.io/your-org/your-team/busybox:pinned-arm64
```

Create namespaces and the named pull Secret before deployment starts; the
mapping does not contain credentials or create Secrets.
Secrets should scope registry authentication to the destination namespace
(for example, `nvcr.io/your-org/your-team`), so those credentials do not shadow
unrelated public or separately authenticated images on the same registry.
The client checks the target cluster architecture and secret availability, merges pull credentials
without removing existing entries, and constrains rendered Pods to the selected
architecture. Unsupported hook layouts stop before Helm applies the release.

For the pinned DPF v26.4.0 integration, configured NVIPAM, kube-state-metrics,
and Kamaji controller defaults become maintained `DPFOperatorConfig` fields.
The derived DPF system image must also contain the selected control-plane and
init-container defaults; mirroring an unchanged DPF system image alone does
not change those embedded defaults. DANTE creates the dedicated
`dante-dpf-control-plane` ServiceAccount before the operator configuration and
refuses to replace an unmanaged account with that name. It preserves additional
pull Secrets on an account previously managed by DANTE.

The local DPF adapter persists these selections for its DNS Deployment and
renders the installed MicroK8s Multus addon into an owned desired manifest on
every prepare. It validates the known Multus manifest identity and images,
without changing installed snap addon files. These selections do not configure
NKE worker images or arbitrary workloads outside the NICo deployment stages.

## Lifecycle API operations

Lifecycle API requests validate their routes against the OpenAPI document and
Git revision loaded from the deployed NICo checkout, then use the private NICo
REST and Keycloak forwards. Client secrets and bearer tokens are held only for
the request lifetime and are never included in operation results, logs, or
archived reports.

The client also issues and revokes short-lived identities from NICo's dedicated
`nico-cli-client` Vault role. The `exercise-nico-machine-flow` stage of
`deploy-nico` uses those identities
to call Forge directly over a local mTLS tunnel, reconcile the DPU BMC
credentials for the population assigned to full lifecycle onboarding, and
enable Site Explorer Machine creation only after all corresponding Expected
Machines exist. The client also reads Forge's
`GetAllExpectedMachinesLinked` result so the stage can wait for Core's predicted
host links before allowing the DPUs to cross the one-shot PXE boundary. Vault
tokens stay on the remote host, private keys remain in memory, and API
descriptors are discovered from the running server rather than copied from
NICo's private generated Go module.

`EnsureBMCRootCredentials` preserves every readable per-MAC credential and is
used by VM onboarding. When Forge reports an unreadable credential, it requires
one exact inventoried MAC/IP and a successful Redfish session using the
configured initial credential before writing. Credentials and session tokens
travel only in memory through HTTPS and the configured SSH transport; session
cleanup is required. A second Forge status read preserves credentials created
during verification. The backend does not support atomic create-if-absent,
and its status response conflates missing entries with storage failures.
`ReconcileBMCRootCredentials` remains the explicit overwrite operation for
callers that intentionally repair simulator credentials.

`IsRetryableForgeReadError` classifies gRPC `Unavailable` and
`DeadlineExceeded` errors for bounded task-owned read polling. The client still
performs one observation per call; this classification must never be used to
replay a Forge mutation.

The client also owns the StratumSIM MicroK8s lifecycle. It validates the
configured image manifest in the Spark registry, applies the dedicated
single-instance Kubernetes resources, waits for exactly one ready endpoint,
loads the NICo-facing DGX H100 Redfish fixture, exposes its deterministic
listener, and supervises the Spark-loopback Service port-forward. It also uses
Forge's dynamic configuration and Expected Machine APIs to verify that NICo
discovers the simulator. Destruction is guarded
by confirmation and the namespace ownership label. These operations support
dry-run without invoking `kubectl` directly from task code.

The opt-in StratumSIM host client checks the exact Expected Machine/BMC link
and requires an existing `HOST_INBAND` network for its configured DHCP relay.
It sends a DHCP discovery packet through the site's DHCP service, uses
anonymous TLS for `DiscoverMachine(create_machine=false)`, and keeps the returned
machine-scoped scout certificate in memory for subsequent scout calls. It does
not borrow a DHCP or Machine-a-Tron service identity, change RBAC, create network
segments, or claim physical boot, TPM attestation, or media-erasure verification.
Unsupported scout actions fail explicitly. `GetForgeMachineSnapshot` and
`GetForgeNetworkSegments` expose read-only lifecycle/network evidence; all these
client operations support explicit dry-run.

The `deploy-nico-vms` stage uses the same in-memory identity and reflected Forge contract
to call `DiscoverMachine(create_machine=true)` for exactly the leading
`force_inject` population. Dante supplies each DPU's real DHCP-created
Machine-interface ID and deterministic BlueField hardware identity, discards
the unused certificate in the discovery response, and lets the stock DPU agent
repeat discovery to obtain its own certificate. This direct path does not invoke
the NICo CLI, Site Explorer, Redfish, or Scout. Dry-run records the intended
Machine creations without opening a tunnel or issuing persistent credentials.

The Machine-flow session adds typed, one-operation calls for Sites, Expected
Machines, Machines, power actions, on-demand Machine validations, Tasks, and
Task Runs. GET failures identify retryable observation errors for task-owned
polling. Site reads include registration status so enrollment tasks can wait
for `Registered` while cleanup callers can still resolve an unregistered Site.
POST, PATCH, and DELETE calls are never retried by the client. A shared
endpoint helper starts only missing remote Kubernetes and local SSH forwards
and returns handles scoped to the caller.

## Expected-resource reconciliation

`MachineFlowSession.ReconcileExpectedResource` reconciles one Expected Machine,
Expected Rack, Expected Switch, or Expected Power Shelf through the deployed
NICo REST contract. It pages through the selected Site, requires exactly one
stable identity match, creates only a missing record, PATCHes only changed
response-visible fields, and reads back every create or patch. A POST conflict
causes a fresh list and readback; it is never interpreted as an upsert.

```go
result, operations, err := session.ReconcileExpectedResource(ctx, nico.ExpectedResourceSpec{
    Kind:          nico.ExpectedSwitchResource,
    SiteID:        siteID,
    ManagementMAC: "02:00:00:00:00:02",
    Desired: map[string]any{
        "switchSerialNumber": "switch-serial",
        "nvosMacAddresses":  []string{"02:00:00:00:00:12"},
        "rackId":            "rack-01",
    },
    CreateCredentials: &nico.ExpectedResourceCredentials{
        DefaultBMCUsername: "admin",
        DefaultBMCPassword: bmcPassword,
        NvOSUsername:       "nvadmin",
        NvOSPassword:       nvOSPassword,
    },
})
// result.Action is created, unchanged, patched, or conflict-recovered.
// operations never retain credential values or HTTP response bodies.
```

The stable key is Site plus management MAC for Machines, Switches, and Power
Shelves; it is Site plus operator rack ID for Racks. Site and lookup values are
intentionally outside `Desired`, so they cannot be sent in PATCH payloads.
Serial numbers remain desired mutable fields and are not alternate lookup keys.
Credentials are write-only: `CreateCredentials` are sent only to POST, while
`RotateCredentials` must be explicitly set before a PATCH includes them.

Expected Machine requests send an explicit `isDpfEnabled` boolean, including
`false`. Existing records are reconciled to the requested DPF mode and read
back after a write. Dry-run Expected Machine results preserve that mode without
sending requests.

## Configuration

The NICo client uses existing workflow configuration rather than adding a new top-level client block.

| Input | Source | Description |
|---|---|---|
| Kubeconfig | `k8s.kubeconfig_path` or earlier stage result | Kubernetes cluster targeted by deploy and validation operations |
| NICo checkout | `deploy-nico.configure-nico.source_path` or a stage block's `source_path` | Unified NVIDIA `infra-controller` checkout containing `helm/` and `helm-prereqs/` |
| Values | Stage block `values_path` or `configure-nico` stage result | Site-specific Helm values kept outside DANTE source |

REST database credentials are read from the operator-generated `nico-rest-pg-creds` Secret and written only to a mode-0600 temporary Helm values file. They are not placed in command arguments or task results.

## Dry-run behavior

Set `global.exec_mode: dry-run`. Prerequisite, bootstrap, Helm, and Kubernetes operations are written to DANTE's action log without mutating external systems. Secret reads use deterministic redacted placeholders.

## Related tasks

- [`deploy-nico`](../Tasks/deploy-nico.md), through its `configure-nico`,
  `deploy-nico-prerequisites`, `deploy-nico-core`, `deploy-nico-rest`,
  `deploy-nico-flow`, `deploy-nico-site-agent`,
  `deploy-nico-vms`,
  `exercise-nico-machine-flow`, and `validate-nico` stage blocks
- [`destroy-nico`](../Tasks/destroy-nico.md), through its
  `destroy-nico-vms`, and
  `deregister-nico-machines` stage blocks
- [`populate-mock-aifactory-data`](../Tasks/populate-mock-aifactory-data.md)
- [`destroy-mock-aifactory-data`](../Tasks/destroy-mock-aifactory-data.md)
- [`deploy-nico-stratum-sim`](../Tasks/deploy-nico-stratum-sim.md)
- [`destroy-nico-stratum-sim`](../Tasks/destroy-nico-stratum-sim.md)
- [`integrate-nico-stratum-sim`](../Tasks/integrate-nico-stratum-sim.md)

## Helper Pod images

`WithHelperPodImage` selects the image and an existing namespace-local pull secret
for temporary Launch Layer credential checks, NATS stream setup, and Exchange
validation Pods. It also applies to credential checks retried during a Launch
Layer Helm deployment. These operations retain the normal client dry-run path.

The corresponding tasks accept `helper_pod`:

| Parameter | Default | Behavior |
| --- | --- | --- |
| `helper_pod.image` | Empty | Uses the task's existing helper image; accepts an explicit tagged or digest-pinned mirror reference. |
| `helper_pod.pull_secret_name` | Empty | Uses an existing image pull secret in the helper Pod's namespace. Empty retains Kubernetes service-account/default credential behavior. |

The PostgreSQL checks use `postgres:16-alpine`. Their tasks are
`apply-cnpg-resources` (helper namespace `launchlayer-dh`) and
`apply-csc-resources` (`cnpg-shared`). Set the same selection on
`deploy-launch-layer-dh`, `deploy-launch-layer-csc`, and
`enable-vmaas-dh-services` when their credential-check retries must use a mirror.
`create-launchlayer-nats-streams` defaults to `natsio/nats-box:latest`, while
`validate-event-bus` defaults to `natsio/nats-box:0.14.5`; both use `event-bus-csc`.

```yaml
tasks:
  validate-event-bus:
    helper_pod:
      image: nvcr.io/0494871591892252/devtech-core/mirror-docker-io-natsio-nats-box:0.14.5
      pull_secret_name: runtime-pulls
```

Publish and verify that mirror before selecting it, and create `runtime-pulls`
in `event-bus-csc`. Helper options do not publish images, copy credentials across
namespaces, or change service accounts. A selected secret must already exist and
have a Kubernetes image-pull-secret type; the client checks only its type.
