# Validate NICo Task

## Overview

`validate-nico` runs NICo's upstream `helm-prereqs/health-check.sh` when a unified checkout is available, then returns structured health results for configured Kubernetes namespaces. The upstream check covers operators, PostgreSQL, certificates, secrets, External Secrets, Core services, Flow, TLS, DNS, and related cross-component gates.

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

## Example

```yaml
tasks:
  validate-nico:
    namespaces:
      - name: nico-system
      - name: nico-rest
      - name: flow
        required: false
```

## Output

The result contains overall `passed` state, whether the upstream health check
ran, plus active and running pod counts, stability status, and a message for
every configured namespace. Successfully completed Job pods are excluded from
the active count. A required namespace passes only when both readiness samples
match, including the aggregate container restart count.
