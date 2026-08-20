# Validate NICo Task

## Overview

`validate-nico` runs NICo's upstream `helm-prereqs/health-check.sh` when a unified checkout is available, then returns structured namespace and exact-resource health results. The upstream check covers operators, PostgreSQL, certificates, secrets, External Secrets, Core services, Flow, TLS, DNS, and related cross-component gates. DANTE's resource gates identify the failing unified-runtime component and verify workload rollout generations, ready replicas, and Service endpoints.

## Parameters

| Parameter | Type | Default | Required | Description |
|---|---|---|---|---|
| `skip` | boolean | `false` | No | Skip validation |
| `fail_on_error` | boolean | `true` | No | Fail when a required gate fails |
| `source_path` | string | `configure-nico` result | No | Unified checkout used for the upstream health check |
| `run_upstream_health_check` | boolean | `true` | No | Run the upstream health check when `source_path` is available |
| `stability_seconds` | integer | `30` | No | Seconds between readiness samples; pod counts and restart totals must remain unchanged |
| `namespaces` | list | See complete list below | No | Namespace checks; specifying any entry replaces all defaults |
| `namespaces[].name` | string | — | Yes | Namespace name |
| `namespaces[].required` | boolean | `true` | No | Whether absence fails validation |
| `resources` | list | See complete list below | No | Exact workload and Service readiness gates; specifying any entry replaces all defaults |
| `resources[].component` | string | — | Yes | Component name included in failure evidence |
| `resources[].kind` | string | — | Yes | `Deployment`, `StatefulSet`, `DaemonSet`, or `Service` |
| `resources[].namespace` | string | — | Yes | Resource namespace |
| `resources[].name` | string | — | Yes | Resource name |
| `resources[].required` | boolean | `true` | No | Whether absence or unreadiness fails validation |
| `resources[].require_endpoints` | boolean | `true` | No | Require a Service to have at least one ready endpoint |

## Default Readiness Coverage

When `namespaces` is omitted or empty, DANTE checks `postgres`, `temporal`,
`nico-system`, `nico-rest`, `flow`, `vault`, `cert-manager`,
`external-secrets`, `metallb-system`, and `local-path-storage`. Supplying one or
more `namespaces` entries replaces this entire default list.

When `resources` is omitted or empty, DANTE applies every exact gate below.
Supplying even one `resources` entry replaces the entire default resource list;
custom entries are not merged with these defaults.

| Component | Kind | Namespace | Default resource names |
|---|---|---|---|
| Core | Deployment | `nico-system` | `nico-api`, `nico-bmc-proxy`, `nico-dhcp`, `nico-hardware-health`, `nico-pxe`, `nico-ssh-console-rs` |
| Core | StatefulSet | `nico-system` | `nico-dns`, `nico-ntp` |
| Core | Service | `nico-system` | `nico-api`, `nico-bmc-proxy`, `nico-dhcp`, `nico-dns`, `nico-hardware-health`, `nico-ntp`, `nico-pxe`, `nico-ssh-console-rs` |
| REST and workflow | Deployment | `nico-rest` | `nico-rest-api`, `nico-rest-cloud-worker`, `nico-rest-site-worker`, `nico-rest-site-manager`, `nico-rest-cert-manager` |
| REST and workflow | StatefulSet | `nico-rest` | `nico-rest-site-agent` |
| REST and workflow | Service | `nico-rest` | `nico-rest-api`, `nico-rest-site-manager`, `nico-rest-cert-manager`, `nico-rest-site-agent` |
| Keycloak | Deployment, Service | `nico-rest` | `keycloak` |
| Flow | Deployment, Service | `flow` | `flow` |
| Temporal | Deployment | `temporal` | `temporal-frontend`, `temporal-history`, `temporal-matching`, `temporal-worker`, `temporal-web`, `temporal-admintools` |
| Temporal | Service | `temporal` | `temporal-frontend`, `temporal-history-headless`, `temporal-matching-headless`, `temporal-worker-headless`, `temporal-web` |
| PostgreSQL operator | Deployment, Service | `postgres` | `postgres-operator` |
| NICo PostgreSQL | StatefulSet, Service | `postgres` | `nico-pg-cluster` |
| Platform PostgreSQL | StatefulSet, Service | `postgres` | `postgres` |
| Vault | StatefulSet, Service | `vault` | `vault` |
| cert-manager | Deployment | `cert-manager` | `cert-manager`, `cert-manager-cainjector`, `cert-manager-webhook` |
| cert-manager | Service | `cert-manager` | `cert-manager-webhook` |
| External Secrets | Deployment | `external-secrets` | `external-secrets`, `external-secrets-cert-controller`, `external-secrets-webhook` |
| External Secrets | Service | `external-secrets` | `external-secrets-webhook` |
| MetalLB | Deployment | `metallb-system` | `metallb-controller` |
| MetalLB | DaemonSet | `metallb-system` | `metallb-speaker` |
| MetalLB | Service | `metallb-system` | `metallb-webhook-service` |
| Local path storage | Deployment | `local-path-storage` | `local-path-provisioner` |

The exact defaults cover the DSX-managed NICo runtime and prerequisites.
Kubernetes-owned `kube-system` resources are intentionally owned by MicroK8s
readiness and NICo's upstream health check rather than duplicated here.

## Example

```yaml
tasks:
  validate-nico:
    namespaces:
      - name: nico-system
      - name: nico-rest
      - name: flow
        required: false
    resources:
      - component: REST
        kind: Deployment
        namespace: nico-rest
        name: nico-rest-api
      - component: REST
        kind: Service
        namespace: nico-rest
        name: nico-rest-api
```

## Output

The result contains overall `passed` state, whether the upstream health check
ran, whether it passed, its failure message when applicable, plus active and
running pod counts, stability status, and a message for every configured
namespace and exact Kubernetes resource. Workload results
include desired and ready counts and require the controller to have observed
the current generation. Service results require a ready EndpointSlice or
Endpoints address by default. Successfully completed Job pods are excluded from
the active count. A required namespace passes only when both readiness samples
match, including the aggregate container restart count.

The task returns the structured result alongside an error. Evidence collected
before a failed exact-resource query is retained, and connection or collection
failures are recorded in `validation_message`. This allows a later
`validate-nico-api` task configured with `run_when: always` and the final
`analyze-nico-run` task to archive the readiness failure even though lifecycle
API operations never begin.
