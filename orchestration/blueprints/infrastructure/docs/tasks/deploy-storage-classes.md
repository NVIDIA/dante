# Deploy Storage Classes Task

## Overview

The `deploy-storage-classes` task creates and configures Kubernetes StorageClasses appropriate for the target environment. It provides a centralized way to manage storage class creation, ensuring downstream tasks like `deploy-ddcs`, `deploy-gxcache`, `deploy-ucc`, and `deploy-nvcf-control-plane` have access to the correct storage class.

The task automatically selects the appropriate storage class based on the environment:

- **AWS (EKS, NVCF-BYOC)**: Creates a `gp3` StorageClass using the AWS EBS CSI driver
- **MicroK8s**: Uses the built-in `microk8s-hostpath` storage class
- **Generic K8s**: Uses the built-in `microk8s-hostpath` storage class

## Configuration

The `deploy-storage-classes` task configuration is defined under the `tasks.deploy-storage-classes` section of your `dante.yaml` file.

```yaml
tasks:
  deploy-storage-classes:
    skip: false
    name: ""
    values: {}
    aws:
      ebs_csi_rollout_timeout_seconds: 600
```

## Configuration Parameters

### Global Parameters

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `skip` | boolean | `false` | No | When set to `true`, the entire task is skipped |
| `name` | string | `""` | No | Override the default storage class name (empty uses environment default) |
| `values` | map | `{}` | No | Override values for the storage class manifest (merged with defaults) |

### AWS Configuration

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `aws.ebs_csi_rollout_timeout_seconds` | integer | `600` | No | Timeout in seconds for EBS CSI driver rollout |

## Examples

### Basic Usage (Use Defaults)

```yaml
global:
  environment: "nvcf-byoc"

tasks:
  deploy-storage-classes: {}
```

### Custom Storage Class Name

```yaml
tasks:
  deploy-storage-classes:
    name: "fast-storage"
```

### Custom AWS EBS Parameters

```yaml
tasks:
  deploy-storage-classes:
    name: "gp3-encrypted"
    values:
      parameters:
        type: "gp3"
        encrypted: "true"
        iops: "4000"
        throughput: "250"
```

### Skip Storage Class Creation

```yaml
tasks:
  deploy-storage-classes:
    skip: true
```

## Prerequisites

### AWS (EKS, NVCF-BYOC)

- **EBS CSI Driver**: The AWS EBS CSI driver must be installed and running in the cluster
- **Kubeconfig**: Valid kubeconfig (typically from `get-kube-config` or `deploy-k8s` task)

### MicroK8s

- **MicroK8s Storage Addon**: The `hostpath-storage` addon should be enabled (`microk8s enable hostpath-storage`)
- **SSH Access**: SSH access to the MicroK8s node for configuration

## How It Works

### AWS Environments (EKS, NVCF-BYOC)

1. **EBS CSI Driver Check**: Verifies the AWS EBS CSI driver deployment and daemonset exist
2. **EBS CSI Driver Rollout**: Waits for the driver to be fully ready
3. **StorageClass Check**: Checks if the storage class already exists
4. **StorageClass Creation**: Creates the gp3 StorageClass with default or overridden parameters
5. **Result Storage**: Stores the created storage class name in results for downstream tasks

Default AWS StorageClass manifest:

```yaml
apiVersion: storage.k8s.io/v1
kind: StorageClass
metadata:
  name: gp3
provisioner: ebs.csi.aws.com
volumeBindingMode: WaitForFirstConsumer
parameters:
  type: gp3
  encrypted: "true"
```

### MicroK8s / Generic K8s Environments

1. **Use Default**: Simply returns `microk8s-hostpath` as the default storage class (no creation needed)

## Output

The `deploy-storage-classes` task returns a `Result` object with the following fields:

| Field | Type | Description |
|-------|------|-------------|
| `DefaultStorageClass` | string | The name of the storage class created or configured |

The result is available to subsequent tasks via `WorkflowResults.DeployStorageClasses`.

### Downstream Task Integration

The following tasks automatically use the `DefaultStorageClass` from this task's results if no explicit storage class is configured:

- `deploy-ddcs`
- `deploy-gxcache`
- `deploy-ucc`
- `deploy-nvcf-control-plane`

Storage class priority for downstream tasks:

1. **Task config**: Explicit `storage_class.name` in task configuration
2. **deploy-storage-classes result**: `DefaultStorageClass` from this task
3. **Helm chart default**: Empty value lets Helm use its default

## Dependencies

- **get-kube-config** or **deploy-k8s**: Required to obtain kubeconfig
- **AWS EBS CSI Driver**: Required for AWS environments

## Related Tasks

- `deploy-ddcs` - Uses storage class for DDCS volumes
- `deploy-gxcache` - Uses storage class for GxCache volumes
- `deploy-ucc` - Uses storage class for UCC volumes
- `deploy-nvcf-control-plane` - Uses storage class for Cassandra, NATS, and OpenBao volumes

## Troubleshooting

### Common Issues

1. **EBS CSI Driver Not Found**: Ensure the AWS EBS CSI driver addon is enabled on your EKS cluster
2. **EBS CSI Driver Timeout**: Increase `aws.ebs_csi_rollout_timeout_seconds` if the driver takes longer to start
3. **StorageClass Already Exists**: The task is idempotent and will skip creation if the storage class exists

### Debug Tips

- Check EBS CSI driver status: `kubectl get pods -n kube-system | grep ebs-csi`
- List storage classes: `kubectl get storageclass`
- Describe storage class: `kubectl describe storageclass gp3`
- For MicroK8s, verify addon: `microk8s status | grep hostpath-storage`

