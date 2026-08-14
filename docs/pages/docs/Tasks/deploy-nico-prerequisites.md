# Deploy NICo Prerequisites Task

## Overview

`deploy-nico-prerequisites` runs the upstream prerequisites-only installer with `--skip-core --skip-rest`. This preserves NICo's authoritative ordering for storage, PostgreSQL, MetalLB, cert-manager, PKI, Vault, External Secrets, and NICo prerequisite resources.

Set `manage: false` when DSX already owns these services.

## Parameters

| Parameter | Type | Default | Required | Description |
|---|---|---|---|---|
| `skip` | boolean | `false` | No | Skip this task |
| `manage` | boolean | `true` | No | Deploy prerequisites; false records reuse |
| `source_path` | string | `configure-nico` result | Conditional | Unified `infra-controller` checkout |
| `environment` | map | `{}` | No | Non-secret installer environment overrides |
| `extra_args` | list | `[]` | No | Additional supported `setup.sh` arguments |

## Example

```yaml
tasks:
  deploy-nico-prerequisites:
    manage: false
```

Secrets such as registry credentials should be supplied through the process environment or pre-created Kubernetes Secrets, not the workflow file.
