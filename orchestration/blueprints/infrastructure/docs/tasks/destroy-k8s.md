# Destroy K8s Task

## Overview

The `destroy-k8s` task is responsible for destroying and cleaning up Kubernetes clusters across various cloud providers. This task supports destruction of EKS and AKS clusters, removing all associated resources.

## Configuration

The `destroy-k8s` task configuration is defined under the `tasks.destroy-k8s` section of your `dante.yaml` file.

```yaml
tasks:
  destroy-k8s:
    skip: false                    # Optional: Skip this task entirely
    cluster_name: "my-cluster"     # Name of the cluster to destroy
    eks:                          # EKS-specific configuration
      omniverse_stack: "kas"
    aks:                          # AKS-specific configuration
      resource_group_name: "my-resource-group"
      subscription_id: "subscription-id"
      tenant_id: "tenant-id"
      client_id: "client-id"
      client_secret: "client-secret"
      cluster_name: "my-aks-cluster"
```

### Global Parameters

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `skip` | boolean | `false` | No | When set to `true`, the entire task is skipped |
| `cluster_name` | string | - | No | Name of the cluster to destroy |

### EKS Configuration

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `omniverse_stack` | string | `"kas"` | **Yes** | Omniverse stack name (`kas` or `ovonsm`). **Must match the value used in deploy-k8s.** |
| `region` | string | - | No | AWS region (uses `aws.region` if not specified) |
| `availability_zones` | list | - | No | List of availability zones (should match deploy-k8s) |

**Note:** Storage and notification infrastructure resources are tracked in Terraform state and do not need to be re-specified for destroy. The `tofu destroy` operation will tear down all resources present in state regardless of the variable values passed.

### AKS Configuration

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `resource_group_name` | string | - | Yes | Azure Resource Group name |
| `subscription_id` | string | - | Yes | Azure Subscription ID |
| `tenant_id` | string | - | Yes | Azure Tenant ID |
| `client_id` | string | - | Yes | Azure Client ID |
| `client_secret` | string | - | Yes | Azure Client Secret |
| `cluster_name` | string | - | Yes | Name of the AKS cluster to destroy |

## Examples

### Basic EKS Destruction (KAS)

```yaml
global:
  environment: eks

aws:
  region: "us-west-2"

tasks:
  destroy-k8s:
    cluster_name: "my-eks-cluster"
    eks:
      omniverse_stack: "kas"
```

### AKS Destruction

```yaml
global:
  environment: aks


aks:
  subscription_id: "subscription-id"

tasks:
  destroy-k8s:
    cluster_name: "my-aks-cluster"
    aks:
      resource_group_name: "my-resource-group"
      subscription_id: "subscription-id"
      tenant_id: "tenant-id"
      client_id: "client-id"
      client_secret: "client-secret"
      cluster_name: "my-aks-cluster"
```

### Skip K8s Destruction

```yaml
global:
  environment: noop

tasks:
  destroy-k8s:
    skip: true
```

## Output

The `destroy-k8s` task returns a `Result` object. Currently, this task does not return specific output values but performs destruction operations and logs cleanup results.

**Note:** This task is primarily used for cleanup and does not return structured output data.

## Supported Environments

- **EKS** - Amazon Elastic Kubernetes Service
- **AKS** - Azure Kubernetes Service

## Related Tasks

- `deploy-k8s` - Kubernetes cluster deployment
- `remove-infra` - Infrastructure cleanup
