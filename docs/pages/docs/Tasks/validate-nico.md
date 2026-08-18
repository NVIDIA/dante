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
| `namespaces` | list | `postgres`, `temporal`, `nico-system`, `nico-rest`, `flow` | No | Namespace checks |
| `namespaces[].name` | string | — | Yes | Namespace name |
| `namespaces[].required` | boolean | `true` | No | Whether absence fails validation |
| `resources` | list | Unified Core, REST, Temporal, Keycloak, Flow, and site-agent resources | No | Exact workload and Service readiness gates |
| `resources[].component` | string | — | Yes | Component name included in failure evidence |
| `resources[].kind` | string | — | Yes | `Deployment`, `StatefulSet`, `DaemonSet`, or `Service` |
| `resources[].namespace` | string | — | Yes | Resource namespace |
| `resources[].name` | string | — | Yes | Resource name |
| `resources[].required` | boolean | `true` | No | Whether absence or unreadiness fails validation |
| `resources[].require_endpoints` | boolean | `true` | No | Require a Service to have at least one ready endpoint |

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
ran, plus active and running pod counts, stability status, and a message for
every configured namespace and exact Kubernetes resource. Workload results
include desired and ready counts and require the controller to have observed
the current generation. Service results require a ready EndpointSlice or
Endpoints address by default. Successfully completed Job pods are excluded from
the active count. A required namespace passes only when both readiness samples
match, including the aggregate container restart count.
