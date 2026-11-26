# Deploy Container Cache Task

## Overview

The `deploy-containercache` task deploys the NVCF Container Cache Helm chart (`nvcf-byoc/nvcf-container-cache`) into a Kubernetes cluster. This task is designed to set up a distributed container caching layer that can cache container images from registries like `nvcr.io` and `docker.io`, improving pull times and reducing bandwidth usage.

The task handles namespace creation, optional StorageClass provisioning, NGC registry secret management, and verifies that all pods are running successfully after deployment.

## Configuration

The `deploy-containercache` task configuration is defined under the `tasks.deploy-containercache` section of your `dante.yaml` file.

```yaml
tasks:
  deploy-containercache:
    skip: false                         # Optional: Skip this task entirely
    name: "containercache"              # Helm release name
    namespace: "container-caching"      # Kubernetes namespace
    chart: "nvcf-byoc/nvcf-container-cache"  # Helm chart reference
    version: "0.22.0"                   # Chart version
    storage_class:                      # Optional: Create StorageClass
      enabled: true
      name: "gp2"
      type: "gp2"
    registry_secret:                    # Docker registry secret
      enabled: true
      name: "ngc-container-pull"
      server: "nvcr.io"
    check_ebs_csi_driver: true          # Verify EBS CSI driver is ready
    ebs_csi_rollout_timeout_seconds: 600  # Timeout for CSI driver check
    values:                             # Helm chart values overrides
      replicaCount: 3
      targetHost: "nvcr.io,docker.io"
      cache:
        maxSize: "180g"
```

### Global Parameters

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `skip` | boolean | `false` | No | When set to `true`, the entire task is skipped |
| `name` | string | `"containercache"` | No | Name of the Helm release |
| `namespace` | string | `"container-caching"` | No | Kubernetes namespace to deploy into |
| `chart` | string | `"nvcf-byoc/nvcf-container-cache"` | No | Full Helm chart reference |
| `version` | string | `"0.22.0"` | No | Helm chart version to install |
| `check_ebs_csi_driver` | boolean | `true` | No | Check if AWS EBS CSI driver is installed and ready before deploying |
| `ebs_csi_rollout_timeout_seconds` | integer | `600` | No | Timeout in seconds for EBS CSI driver readiness check |

### Storage Class Configuration

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `storage_class.enabled` | boolean | `false` | No | Create an AWS EBS StorageClass before installing the chart |
| `storage_class.name` | string | `"gp2"` | No | Name of the StorageClass to create |
| `storage_class.type` | string | `"gp2"` | No | AWS EBS volume type (e.g., `gp2`, `gp3`, `io1`) |

**Note:** When enabled, this creates a StorageClass using the AWS EBS CSI provisioner with encryption enabled and `WaitForFirstConsumer` binding mode.

### Registry Secret Configuration

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `registry_secret.enabled` | boolean | `true` | No | Ensure a docker-registry secret exists in the namespace |
| `registry_secret.name` | string | `"ngc-container-pull"` | No | Name of the docker-registry secret |
| `registry_secret.server` | string | `"nvcr.io"` | No | Docker registry server URL |

**Note:** The secret uses `$oauthtoken` as the username and your NGC API key as the password. The NGC API key is automatically retrieved from the global NGC configuration.

### Helm Values Overrides

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `values` | map | See below | No | Custom Helm chart values to override defaults |

The task provides comprehensive default values that mirror the chart's `values.yaml`. You can override any of these values by providing them in the `values` map. User-provided values are deep-merged with defaults, with user values taking precedence.

**Default Values Provided:**

```yaml
values:
  affinity:
    nodeAffinity:
      preferredDuringSchedulingIgnoredDuringExecution:
        - weight: 100
          preference:
            matchExpressions:
              - key: node-type
                operator: In
                values: [compute]
  replicaCount: 3
  targetHost: "nvcr.io,docker.io"
  images:
    server: "nvcr.io/nvidia/nvcf-byoc/nvcf-container-cache:v1.1.31"
    exporter: "nginx/nginx-prometheus-exporter:1.0"
    certificates: "nvcr.io/nvidia/nvcf-byoc/nvcf-proxy-tls-certs:1.2.0"
    secrets: ["ngc-container-pull"]
  cache:
    keyStorageSize: "50m"
    maxSize: "180g"
    inactive: "1d"
    valid: "1h"
  persistentVolumeClaim:
    sizeGB: 100
    storageClassName: "gp2"
    sizeProxyGB: 100
  service:
    type: "NodePort"
    port: 30345
  metrics:
    cacheMetricsStorageSize: "300m"
    throughputHistogramBuckets: "25000000, 30000000, 35000000, 40000000, 50000000, 60000000, 80000000, 100000000"
  traces:
    enabled: false
  nucleus:
    enabled: false
  podAnnotations: {}
  podLabels: {}
  vault:
    enabled: false
```

## Examples

### Basic Deployment

Minimal configuration using all defaults:

```yaml
global:
  environment: "nvcf-byoc"

ngc:
  api_key: "nvapi-XXXXXXXX"
  org: "your-ngc-org"
  team: "your-ngc-team"

aws:
  region: "us-east-2"

tasks:
  deploy-containercache:
    version: "0.22.0"
```

### Deployment with Custom Storage

Create a custom StorageClass and configure cache size:

```yaml
global:
  environment: "nvcf-byoc"

ngc:
  api_key: "nvapi-XXXXXXXX"
  org: "your-ngc-org"
  team: "your-ngc-team"

tasks:
  deploy-containercache:
    version: "0.22.0"
    storage_class:
      enabled: true
      name: "gp3-encrypted"
      type: "gp3"
    values:
      persistentVolumeClaim:
        sizeGB: 200
        storageClassName: "gp3-encrypted"
        sizeProxyGB: 200
      cache:
        maxSize: "350g"
```

### Full Production Configuration

Complete configuration with custom node affinity and caching parameters:

```yaml
global:
  environment: "nvcf-byoc"

ngc:
  api_key: "nvapi-XXXXXXXX"
  org: "your-ngc-org"
  team: "your-ngc-team"

aws:
  region: "us-east-2"

tasks:
  deploy-containercache:
    name: "containercache"
    namespace: "container-caching"
    version: "0.22.0"
    storage_class:
      enabled: true
      name: "gp2"
      type: "gp2"
    registry_secret:
      enabled: true
      name: "ngc-container-pull"
      server: "nvcr.io"
    check_ebs_csi_driver: true
    values:
      affinity:
        nodeAffinity:
          preferredDuringSchedulingIgnoredDuringExecution:
            - weight: 100
              preference:
                matchExpressions:
                  - key: node-type
                    operator: In
                    values: [compute]
      replicaCount: 3
      targetHost: "nvcr.io,docker.io"
      images:
        server: "nvcr.io/nvidia/nvcf-byoc/nvcf-container-cache:v1.1.31"
        exporter: "nginx/nginx-prometheus-exporter:1.0"
        certificates: "nvcr.io/nvidia/nvcf-byoc/nvcf-proxy-tls-certs:1.2.0"
        secrets: ["ngc-container-pull"]
      cache:
        keyStorageSize: "50m"
        maxSize: "180g"
        inactive: "1d"
        valid: "1h"
      persistentVolumeClaim:
        sizeGB: 100
        storageClassName: "gp2"
        sizeProxyGB: 100
      service:
        type: "NodePort"
        port: 30345
      metrics:
        cacheMetricsStorageSize: "300m"
        throughputHistogramBuckets: "25000000, 30000000, 35000000, 40000000, 50000000, 60000000, 80000000, 100000000"
      traces:
        enabled: false
      nucleus:
        enabled: false
```

### Skip Container Cache Deployment

```yaml
tasks:
  deploy-containercache:
    skip: true
```

## Task Operations

The `deploy-containercache` task performs the following operations:

1. **Namespace Creation** - Ensures the target namespace exists (defaults to `container-caching`)
2. **Optional StorageClass Creation** - Creates an AWS EBS StorageClass if configured
3. **Registry Secret Management** - Creates or reuses a docker-registry secret for NGC container pulls
4. **EBS CSI Driver Verification** - Optionally checks that the AWS EBS CSI driver is installed and ready
5. **Helm Repository Configuration** - Adds and authenticates to the `nvcf-byoc` Helm repository
6. **Chart Installation** - Installs the container cache chart with merged values
7. **Pod Readiness Verification** - Waits up to 10 minutes for all pods to reach Running or Succeeded state

## Output

The `deploy-containercache` task returns a `Result` object. Currently, this task does not return specific output values but performs deployment operations and logs success status.

**Note:** The task sets `DeployContainercache` in the workflow results to indicate successful completion.

## Supported Environments

- **NVCF BYOC** - NVIDIA Cloud Functions Bring Your Own Cluster
- **EKS** - Amazon Elastic Kubernetes Service (with EBS CSI driver)
- **Generic Kubernetes** - Any Kubernetes cluster with appropriate storage provisioning

## Prerequisites

- A running Kubernetes cluster with kubeconfig available
- NGC API key with access to the `nvcf-byoc` Helm repository
- (AWS only) EBS CSI driver installed if `check_ebs_csi_driver` is enabled
- Sufficient cluster resources to run 3 replicas (default) of the cache pods
- Available persistent volume storage matching the configured size

## Running the Task

To run this task as part of a workflow:

```bash
dante run deploy --workspace ./dante.yaml --workflow deploy
```

Or run just this specific task:

```bash
dante run task --workspace ./dante.yaml --task deploy-containercache
```

## Related Tasks

- `destroy-containercache` - Removes the container cache deployment and cleans up PVCs
- `deploy-k8s` - Kubernetes cluster deployment
- `setup-infra` - Infrastructure setup
- `validate-system` - System validation
