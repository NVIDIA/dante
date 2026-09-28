# Deploy NICo Core Task

## Overview

`deploy-nico-core` idempotently creates the legacy `forge-system` compatibility
namespace and installs or upgrades the `nico` release from the unified
checkout's `helm/` chart. Immediately before Helm starts Core, the task waits
for the Patroni master to be routed by the `nico-pg-cluster` primary Service and
for `nico_system_nico` sessions to report both recovery and transaction
read-only modes disabled. A pod reporting Ready by itself does not satisfy this
gate.

For a separate Core namespace, set `postgresql_cluster` and
`postgresql_database` explicitly. The readiness check targets that database,
and the task does not adopt the default site's legacy `forge-system` namespace.
Use a chart and values file with namespace-scoped resources and disable shared
legacy aliases when another site already owns them.

## Parameters

| Parameter | Type | Default | Required | Description |
|---|---|---|---|---|
| `skip` | boolean | `false` | No | Skip deployment |
| `manage` | boolean | `true` | No | Manage the release; false records reuse |
| `postgresql_namespace` | string | `postgres` | No | Namespace for the Core database readiness check |
| `postgresql_cluster` | string | `nico-pg-cluster` for the default site | Separate site | PostgreSQL cluster name |
| `postgresql_database` | string | `nico_system_nico` for the default site | Separate site | Core database name |
| `source_path` | string | `configure-nico` result | Conditional | Unified checkout |
| `chart_path` | string | `<source_path>/helm` | No | Chart override |
| `values_path` | string | `configure-nico` Core values | No | Site-specific values |
| `release_name` | string | `nico` | No | Helm release |
| `namespace` | string | `nico-system` | No | Kubernetes namespace |
| `version` | string | — | No | Chart version |
| `values` | map | `{}` | No | Additional non-secret Helm values |
| `wait` | boolean | `true` | No | Wait for readiness |
| `wait_jobs` | boolean | `true` | No | Wait for hook jobs |
| `timeout_seconds` | integer | `600` | No | Helm timeout |

## Example

```yaml
tasks:
  deploy-nico-core:
    values:
      global.image.tag: v2.0.0
```
