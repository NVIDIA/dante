# Deploy NICo Flow Task

## Overview

`deploy-nico-flow` idempotently installs or upgrades the current Flow-only NICo release. Before Helm installation it pre-applies the Flow and Temporal client certificates and waits for the Flow PostgreSQL credentials produced by the prerequisite stack. Infra-controller revisions beginning with `856d2e2` removed PSM and NSM from this release, so DANTE does not wait for their retired Vault tokens or database credentials. DANTE forces the PostgreSQL, Vault, Core, and Temporal endpoints to absolute `*.svc.cluster.local.` DNS names so host search domains cannot redirect cluster-local lookups.

## Parameters

| Parameter | Type | Default | Required | Description |
|---|---|---|---|---|
| `skip` | boolean | `false` | No | Skip deployment |
| `manage` | boolean | `true` | No | Manage the release; false records reuse |
| `source_path` | string | `configure-nico` result | Conditional | Unified checkout |
| `chart_path` | string | `<source_path>/helm/charts/nico-flow` | No | Chart override |
| `values_path` | string | `configure-nico` Flow values | No | Site-specific values |
| `release_name` | string | `flow` | No | Helm release |
| `namespace` | string | `flow` | No | Kubernetes namespace |
| `version` | string | — | No | Chart version |
| `values` | map | `{}` | No | Additional non-secret Helm values |
| `wait` | boolean | `true` | No | Wait for readiness |
| `wait_jobs` | boolean | `true` | No | Wait for hook jobs |
| `timeout_seconds` | integer | `600` | No | Helm timeout |
| `prepare_dependencies` | boolean | `true` | No | Prepare certificates and wait for the Flow database credentials |

## Example

```yaml
tasks:
  deploy-nico-flow:
    manage: true
    values_path: ./site/nico-flow.yaml
    values:
      global.image.repository: registry.example.com/nico
      global.image.tag: v2.0.0
```
