# Deploy NICo Prerequisites Task

## Overview

`deploy-nico-prerequisites` runs the upstream prerequisites-only installer with `--skip-core --skip-rest`. This preserves NICo's authoritative ordering for storage, PostgreSQL, MetalLB, cert-manager, PKI, Vault, External Secrets, and NICo prerequisite resources. Set `dpf_enabled: true` to install the DPF operator prerequisites before DPF-enabled Core; DANTE sets `NICO_SKIP_DPF` consistently with this boolean.

Set `manage: false` when DSX already owns these services.

## Parameters

| Parameter | Type | Default | Required | Description |
|---|---|---|---|---|
| `skip` | boolean | `false` | No | Skip this task |
| `manage` | boolean | `true` | No | Deploy prerequisites; false records reuse |
| `dpf_enabled` | boolean | `false` | No | Install DPF prerequisites before DPF-enabled Core |
| `dpf_dpu_interface` | string | unset | No | Control-plane interface where DPF keepalived configures the DPU cluster VIP |
| `dpf_dpu_cluster_vip` | string | unset | No | Virtual IP used by DPUs to reach the NICo control plane when DPF is enabled |
| `source_path` | string | `configure-nico` result | Conditional | Unified `infra-controller` checkout |
| `environment` | map | `{}` | No | Non-secret installer environment overrides |
| `extra_args` | list | `[]` | No | Additional supported `setup.sh` arguments |

## Example

```yaml
tasks:
  deploy-nico-prerequisites:
    dpf_enabled: true
    dpf_dpu_interface: nico-vm-oob
    dpf_dpu_cluster_vip: 192.168.50.232
    manage: true
```

Secrets such as registry credentials should be supplied through the process environment or pre-created Kubernetes Secrets, not the workflow file.
