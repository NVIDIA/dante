# Deploy NICo Flow Task

## Overview

`deploy-nico-flow` idempotently installs or upgrades the NICo Flow release containing Flow, PSM, and NSM. Before Helm installation it pre-applies the Flow and Temporal client certificates and waits for the Vault tokens and PostgreSQL credentials produced by the prerequisite stack.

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
| `prepare_dependencies` | boolean | `true` | No | Prepare certificates and wait for Vault and database credentials |
| `direct_pod_endpoints` | boolean | `false` | No | Resolve the Temporal frontend pod IP directly for a single-node lab with an unavailable Kubernetes Service dataplane |

## Example

```yaml
tasks:
  deploy-nico-flow:
    manage: true
    values_path: ./site/nico-flow.yaml
    direct_pod_endpoints: true
    values:
      global.image.repository: registry.example.com/nico
      global.image.tag: v2.0.0
```

Leave `direct_pod_endpoints` disabled on a normal Kubernetes cluster. Enable it
only when pod networking works but traffic through the Temporal Service does
not.
