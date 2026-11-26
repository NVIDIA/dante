# Deploy Storage API Discovery

## Overview

The `deploy-storage-api-discovery` task deploys a Storage API discovery-service Helm chart into an existing Kubernetes cluster. The chart repository and chart name have no private NVIDIA defaults and must be supplied explicitly.

## Configuration

```yaml
tasks:
  deploy-storage-api-discovery:
    name: "storage-api-discovery-service"
    namespace: "storage-api"
    repo: "https://helm.ngc.nvidia.com/your-ngc-org/your-repository"
    chart: "ngc/discovery-service"
    version: "1.0.0"
    registry_secret:
      enabled: true
      name: "regcred"
      server: "nvcr.io"
      username: "$oauthtoken"
    notifications:
      enabled: false
```

### Parameters

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `skip` | boolean | `false` | No | Skip the deployment |
| `name` | string | `"storage-api-discovery-service"` | No | Helm release name |
| `namespace` | string | `"storage-api"` | No | Kubernetes namespace |
| `repo` | string | `""` | Yes | User-supplied Helm repository URL |
| `chart` | string | `""` | Yes | User-supplied Helm chart reference |
| `version` | string | `""` | No | Chart version; empty selects the repository default |
| `work_dir` | string | `"storage-api-discovery-workspace"` | No | Local chart workspace |
| `values` | map | `{}` | No | Additional Helm values |
| `ngc_repo_token` | string | `""` | No | Repository token; falls back to `ngc.api_key` |
| `registry_secret.enabled` | boolean | `true` | No | Create an image-pull secret |
| `registry_secret.name` | string | `"regcred"` | No | Image-pull secret name |
| `registry_secret.server` | string | `"nvcr.io"` | No | Container registry server |
| `registry_secret.username` | string | `"$oauthtoken"` | No | Container registry username |
| `notifications.enabled` | boolean | `false` | No | Include notification-service discovery entries |

When `deploy-notifications` runs earlier in the workflow, its service endpoints automatically populate the notification discovery entries.

## Example Workflow

```yaml
workflows:
  deploy:
    - name: deploy-storage-api-discovery
```
