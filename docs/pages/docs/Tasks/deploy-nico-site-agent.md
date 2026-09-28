# Deploy NICo Site Agent Task

## Overview

`deploy-nico-site-agent` idempotently installs or upgrades the site-local agent after Core, REST, and Flow are reachable. It reuses the prior site UUID or generates one, seeds the matching REST site record, pre-applies its NICo client certificate, creates the per-site Temporal namespace, and then installs the chart with the resolved identity. DANTE forces its PostgreSQL, Core, Flow, Temporal, and site-manager endpoints to absolute `*.svc.cluster.local.` DNS names.

For an additional site, first register the Site through REST and provision its
own database, Core, pairing secret and certificate trust. Set
`prepare_dependencies: false`, `site_uuid`, and an explicit `core_address`.
A non-default namespace rejects the single-site bootstrap. The explicit Core
address is retained across redeploys; it overrides the default vmctl endpoint.

## Parameters

| Parameter | Type | Default | Required | Description |
|---|---|---|---|---|
| `skip` | boolean | `false` | No | Skip deployment |
| `manage` | boolean | `true` | No | Manage the release; false records reuse |
| `source_path` | string | `configure-nico` result | Conditional | Unified checkout |
| `chart_path` | string | `<source_path>/helm/rest/nico-rest-site-agent` | No | Chart override |
| `values_path` | string | `configure-nico` site-agent values | No | Site-specific values |
| `release_name` | string | `nico-rest-site-agent` | No | Helm release |
| `namespace` | string | `nico-rest` | No | Kubernetes namespace |
| `version` | string | — | No | Chart version |
| `values` | map | `{}` | No | Additional non-secret Helm values |
| `wait` | boolean | `true` | No | Wait for readiness |
| `wait_jobs` | boolean | `true` | No | Wait for hook jobs |
| `timeout_seconds` | integer | `600` | No | Helm timeout |
| `prepare_dependencies` | boolean | `true` | No | Prepare the REST site record, certificate, and Temporal namespace |
| `core_address` | string | Default Core service | Separate site | Explicit Core gRPC host:port; required outside `nico-rest` |
| `site_uuid` | string | Prior installation or generated UUID | No | Stable site identity override |
| `site_name` | string | `siteName` in prerequisite values | No | Site name used for the REST record |
| `organization` | string | `ncx` | No | NICo organization used for the REST record |
| `flow_enabled` | boolean | `true` | No | Enable site-agent Flow gRPC integration |

## Example

```yaml
tasks:
  deploy-nico-site-agent:
    values_path: ./site/nico-site-agent.yaml
    site_name: dsx-site-01
    organization: test-org
    values:
      global.image.repository: registry.example.com/nico
      global.image.tag: v2.0.0
```
