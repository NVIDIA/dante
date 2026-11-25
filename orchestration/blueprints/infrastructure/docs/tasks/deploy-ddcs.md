# Deploy DDCS Task

## Overview

The `deploy-ddcs` task deploys the Omniverse Distributed Data Caching System (DDCS) into an existing Kubernetes cluster using Helm. DDCS is a high-performance distributed key-value storage system designed for caching USD geometry data and other assets in Omniverse workflows.

## Configuration

The `deploy-ddcs` task configuration is defined under the `tasks.deploy-ddcs` section of your `dante.yaml` file.

```yaml
tasks:
  deploy-ddcs:
    skip: false
    name: "ddcs"
    namespace: "ddcs"
    chart: "omniverse/ddcs"
    version: "1.0.0"
    work_dir: "ddcs-workspace"
    values: {}
    storage_class:
      enabled: true
      name: "gp3"
    registry_secret:
      enabled: true
      name: "ngc-container-pull"
      server: "nvcr.io"
    check_ebs_csi_driver: true
    ebs_csi_rollout_timeout_seconds: 600
```

## Configuration Parameters

### Global Parameters

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `skip` | boolean | `false` | No | When set to `true`, the entire task is skipped |
| `name` | string | `"ddcs"` | No | Name of the Helm release |
| `namespace` | string | `"ddcs"` | No | Namespace to deploy into |
| `chart` | string | `"omniverse/ddcs"` | No | Full chart reference (e.g., omniverse/ddcs) |
| `version` | string | `""` | No | Optional chart version to pin |
| `work_dir` | string | `"ddcs-workspace"` | No | Scratch directory where helm charts and values will be stored |
| `values` | map | `{}` | No | Values to merge with the default Helm values |
| `check_ebs_csi_driver` | boolean | `true` | No | Check for EBS CSI driver presence and readiness before install |
| `ebs_csi_rollout_timeout_seconds` | integer | `600` | No | Timeout in seconds for EBS CSI driver rollout |

### Storage Class Configuration

The storage class configuration allows automatic creation of an AWS EBS gp3 StorageClass for DDCS volumes.

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `storage_class.enabled` | boolean | `false` | No | Enable creation of StorageClass |
| `storage_class.name` | string | `"gp3"` | No | Name of the StorageClass |

### Registry Secret Configuration

The registry secret configuration manages NGC container registry credentials.

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `registry_secret.enabled` | boolean | `true` | No | Enable creation of registry secret |
| `registry_secret.name` | string | `"ngc-container-pull"` | No | Name of the registry secret |
| `registry_secret.server` | string | `"nvcr.io"` | No | Docker registry server URL |

## Examples

### Basic DDCS Deployment

```yaml
global:
  environment: "nvcf-byoc"

ngc:
  org: "your-ngc-org"
  api_key: "nvapi-xxxxx"

tasks:
  deploy-ddcs: {}
```

### DDCS with Custom Storage and Values

```yaml
global:
  environment: "nvcf-byoc"

ngc:
  org: "your-ngc-org"
  api_key: "nvapi-xxxxx"

tasks:
  deploy-ddcs:
    storage_class:
      enabled: true
      name: "gp3"
    values:
      replicas: 3
      cluster:
        container:
          resources:
            requests:
              memory: "32Gi"
          storage:
            volume:
              size: "1000Gi"
          settings:
            storageLimit: "800G"
            engine:
              sys.cache_size: "20G"
              sys.block_cache_size: "15G"
      monitoring:
        enabled: true
```

### Skip DDCS Deployment

```yaml
tasks:
  deploy-ddcs:
    skip: true
```

## Prerequisites

- **Kubernetes Cluster**: A running Kubernetes cluster (EKS recommended for AWS deployments)
- **NGC Credentials**: Valid NGC API key for pulling DDCS container images
- **EBS CSI Driver**: Required for persistent volume provisioning on AWS EKS
- **Kubeconfig**: Valid kubeconfig (typically from `get-kube-config` or `deploy-k8s` task)

## How It Works

The `deploy-ddcs` task performs the following operations:

1. **Namespace Creation**: Creates the target namespace if it doesn't exist
2. **StorageClass Creation** (Optional): Creates a gp3 StorageClass for AWS EBS volumes
3. **Registry Secret Creation**: Creates a docker-registry secret for pulling images from NGC
4. **EBS CSI Driver Check**: Verifies the AWS EBS CSI driver is installed and ready
5. **Helm Repository Setup**: Adds the Omniverse Helm repository with NGC authentication
6. **Chart Pull**: Downloads the DDCS Helm chart to the work directory
7. **Values Merge**: Merges user-provided values with intelligent defaults
8. **Helm Install**: Installs the chart with the merged values and waits for deployment

### Default Values

The task provides intelligent defaults for DDCS:

- **Replicas**: 1 DDCS node
- **Memory Request**: 28Gi per node
- **Storage**: 500Gi PVC per node with gp2/gp3 StorageClass
- **Storage Limit**: 412G usable cache space
- **Cache Size**: 16G system cache, 10G block cache
- **Affinity**: Prefers compute nodes, avoids pod co-location
- **Monitoring**: Disabled by default

These defaults can be overridden using the `values` field.

### Diagnostics on Failure

If the Helm install fails, the task automatically emits diagnostic information including:

- Pod status and events
- PVC status
- Namespace events
- Detailed pod descriptions for non-running pods

## Output

The `deploy-ddcs` task returns a `Result` object. The result is available to subsequent tasks via `WorkflowResults.DeployDdcs`.

## Dependencies

- **get-kube-config** or **deploy-k8s**: Required to obtain kubeconfig
- **NGC Client**: Requires NGC credentials for registry access
- **AWS EBS CSI Driver**: Required for persistent storage on EKS

## Related Tasks

- `destroy-ddcs` - Uninstall DDCS deployment
- `deploy-k8s` - Deploy EKS cluster
- `deploy-gxcache` - Deploy GxCache for texture caching
- `deploy-ucc` - Deploy Universal Content Cache

## Troubleshooting

### Common Issues

1. **EBS CSI Driver Not Found**: Ensure the AWS EBS CSI driver addon is enabled on your EKS cluster
2. **Helm Install Timeout**: Check pod events and logs; may need to adjust resource requests
3. **PVC Stuck in Pending**: Verify StorageClass exists and EBS CSI driver is ready
4. **Image Pull Errors**: Verify NGC API key is valid and has access to the DDCS chart

### Debug Tips

- Check the work directory for generated `values.yaml` to verify merged configuration
- Use `kubectl get pods -n ddcs` to check pod status
- Use `kubectl describe pvc -n ddcs` to check volume provisioning
- Review pod logs with `kubectl logs -n ddcs <pod-name>`
- Ensure EBS CSI driver pods are running: `kubectl get pods -n kube-system | grep ebs-csi`

