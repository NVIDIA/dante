# Deploy Memcached Task

## Overview

The `deploy-memcached` task deploys memcached into an existing Kubernetes cluster using the [bitnami/memcached](https://artifacthub.io/packages/helm/bitnami/memcached) Helm chart.

## Parameters

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `skip` | boolean | `false` | No | Skip the task when set to `true`. |
| `name` | string | `"memcached-service-r3"` | No | Helm release name. |
| `namespace` | string | `"omni-streaming"` | No | Namespace to deploy into. |
| `chart` | string | `"bitnami/memcached"` | No | Full chart reference. |
| `repo` | string | `"https://charts.bitnami.com/bitnami"` | No | Helm repository URL. |
| `version` | string | `""` | No | Optional chart version to pin. |
| `work_dir` | string | `"memcached-workspace"` | No | Scratch directory for generated values. |
| `values` | map | `{}` | No | Values merged with the task defaults. |

## Examples

### Basic Deployment

```yaml
global:
  environment: "nvcf-byoc"

tasks:
  deploy-memcached: {}

workflows:
  deploy:
    - name: get-kube-config
    - name: deploy-memcached
```

### Custom Values

```yaml
tasks:
  deploy-memcached:
    namespace: "my-namespace"
    values:
      replicaCount: 2
      resources:
        limits:
          memory: "32Gi"
          cpu: "8"
        requests:
          memory: "16Gi"
          cpu: "4"
```

## Related Tasks

- `get-kube-config` - Retrieve kubeconfig for an existing cluster.
- `deploy-k8s` - Deploy EKS, AKS, MicroK8s, or BYOC cluster infrastructure.
