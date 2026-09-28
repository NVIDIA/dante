# Deploy NICo Prerequisites Task

## Overview

`deploy-nico-prerequisites` runs the upstream prerequisites-only installer with `--skip-core --skip-rest`. This preserves NICo's authoritative ordering for storage, PostgreSQL, MetalLB, cert-manager, PKI, Vault, External Secrets, and NICo prerequisite resources. Set `dpf.enabled: true` to install the DPF operator prerequisites before DPF-enabled Core; DANTE sets `NICO_SKIP_DPF` consistently with this boolean.

Set `manage: false` when DSX already owns these services.

The NICo client runs `setup.sh` through SSH. Its Helmfile commands use a temporary
Helm wrapper that retries HTTP chart archive downloads returning 429, 500, 502,
503, or 504. By default it allows three total attempts, waiting 5 seconds and
then 10 seconds. Each retry repeats only the failing Helm command, before its
release installation starts. Earlier releases and the setup script are not
replayed. Authorization, missing-chart, TLS, Kubernetes API, hook, and readiness
errors fail immediately. Original stderr and retry attempts remain in the log.
The wrapper is removed when the installer exits; the host's Helm executable and
upstream source files are preserved. Dry-run records this operation without
creating the wrapper or contacting the host.

On ARM64 hosts, the wrapper selects `ghcr.io/zalando/postgres-operator` for the
`postgres-operator/postgres-operator` chart while retaining its selected image
tag. This upstream repository supplies native ARM64 images; the chart's legacy
registry defaults to an x86-64 image for the pinned release.

## Parameters

| Parameter | Type | Default | Required | Description |
|---|---|---|---|---|
| `skip` | boolean | `false` | No | Skip this task |
| `manage` | boolean | `true` | No | Deploy prerequisites; false records reuse |
| `dpf.enabled` | boolean | `true` | No | Install DPF prerequisites before DPF-enabled Core |
| `dpf.dpu_interface` | string | DPF preparation result, otherwise unset | No | Control-plane interface where DPF keepalived configures the DPU cluster VIP |
| `dpf.dpu_cluster_vip` | string | DPF preparation result, otherwise unset | No | Virtual IP used by DPUs to reach their DPF-managed Kubernetes API |
| `source_path` | string | `configure-nico` result | Conditional | Unified `infra-controller` checkout |
| `environment` | map | `{}` | No | Non-secret installer environment overrides |
| `extra_args` | list | `[]` | No | Additional supported `setup.sh` arguments |
| `chart_download_attempts` | integer | `3` | No | Maximum attempts for transient HTTP chart archive download errors in Helmfile commands. Set to `1` to disable these retries. |
| `chart_download_retry_delay` | duration | `5s` | No | Positive base delay, multiplied by the failed attempt number before each retry. |

## Example

```yaml
tasks:
  deploy-nico-prerequisites:
    chart_download_attempts: 3
    chart_download_retry_delay: 5s
    dpf:
      enabled: true
      dpu_interface: nico-vm-oob
      dpu_cluster_vip: 192.168.50.232
    manage: true
```

Secrets such as registry credentials should be supplied through the process environment or pre-created Kubernetes Secrets, not the workflow file.

DPF settings must use this task’s `dpf` mapping. This replaces the flat
`dpf_*` options; update existing configurations to the nested format.
Omitting `dpf` keeps DPF enabled (its default).
