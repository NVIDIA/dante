# Deploy NVCA Operator

## Overview

Installs the NVCA Operator (NVCF BYOC operator) into an existing Kubernetes cluster using Helm. The task:

- Adds the configured Helm repository (with NGC authentication)
- Creates the target namespace (idempotent)
- Creates a docker-registry pull secret from your NGC API key (optional)
- Pulls and untars the chart into a working directory
- Writes a `values.yaml` composed from task and user overrides
- Installs the release with `--wait` and logs diagnostics if something fails
- Waits for all pods in the namespace to be Running or Succeeded

This task is invoked automatically by `setup-infra` for `generic-k8s` and `microk8s` environments. It replaces the prior inline install in the BYOC flow.

## Parameters

| Parameter | Type | Default | Required | Description |
|----------|------|---------|----------|-------------|
| `name` | string | `nvca-operator` | No | Helm release name |
| `namespace` | string | `nvca-operator` | No | Target namespace |
| `chart` | string | `nvcf/nvca-operator` | No | Full Helm chart reference |
| `repo` | string | `https://helm.ngc.nvidia.com/nvidia/nvcf-byoc` | No | Helm repo URL |
| `version` | string | `""` | No | Chart version; leave empty to use repo default |
| `work_dir` | string | `nvca-operator-workspace` | No | Work directory for pulled chart and values |
| `values` | map | `{}` | No | Additional Helm values; merged last to win |
| `cluster_id` | string | `""` | No | BYOC Cluster ID to pass in values (optional) |
| `cluster_service_key` | string | `""` | No | BYOC Cluster Service Key for `ngcConfig.serviceKey` (optional) |
| `registry_secret.enabled` | bool | `true` | No | Create a docker-registry secret for nvcr.io |
| `registry_secret.name` | string | `nvcr-creds` | No | Secret name |
| `registry_secret.server` | string | `nvcr.io` | No | Docker registry server |
| `registry_secret.username` | string | `'$oauthtoken'` | No | Username for registry authentication |
| `skip` | bool | `false` | No | If true, skip this task |

Notes:

- If `cluster_id` or `cluster_service_key` are provided, the task will attempt to fetch your org’s `ncaID` and write `values` with `ngcConfig.serviceKey`, `username`, `clusterID`, and `ncaID`. User-provided `values` always take precedence.

## Requirements

- `ngc.api_key` must be configured for accessing NGC Helm and nvcr.io
- `k8s.kubeconfig` (for generic clusters) or MicroK8s access via `setup-infra`

## Examples

### Install with explicit version and BYOC parameters

```yaml
tasks:
  deploy-nvca-operator:
    version: "1.15.7"
    cluster_id: "AAAAAAAA-BBBB-CCCC-DDDD-EEEEEEEEEEEE"
    cluster_service_key: "${NVCF_CLUSTER_SERVICE_KEY}"
```

### Override values

```yaml
tasks:
  deploy-nvca-operator:
    values:
      resources:
        limits:
          cpu: 500m
          memory: 512Mi
        requests:
          cpu: 200m
          memory: 256Mi
```

### Skip in a workflow

```yaml
tasks:
  deploy-nvca-operator:
    skip: true
```

## Usage with setup-infra

`setup-infra` invokes this task for `generic-k8s` and `microk8s` to prepare NVCA components before other application installs. You can still override parameters in `tasks.deploy-nvca-operator`, and they will be used when `setup-infra` delegates to this task.


