# Deploy NICo Core Task

## Overview

`deploy-nico-core` idempotently creates the legacy `forge-system` compatibility
namespace and installs or upgrades the `nico` release from the unified
checkout's `helm/` chart. Immediately before Helm starts Core, the task waits
for the Patroni master to be routed by the `nico-pg-cluster` primary Service and
for `nico_system_nico` sessions to report both recovery and transaction
read-only modes disabled. A pod reporting Ready by itself does not satisfy this
gate.

## Parameters

| Parameter | Type | Default | Required | Description |
|---|---|---|---|---|
| `skip` | boolean | `false` | No | Skip deployment |
| `manage` | boolean | `true` | No | Manage the release; false records reuse |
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
