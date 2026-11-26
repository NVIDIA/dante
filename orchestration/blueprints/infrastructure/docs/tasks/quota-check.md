# Quota Check Task

## Overview

The `quota-check` task is responsible for validating resource quotas and capacity in cloud environments. This task checks GPU availability, instance quotas, and ensures sufficient resources are available for deployment across various cloud providers.

## Configuration

The `quota-check` task configuration is defined under the `tasks.quota-check` section of your `dante.yaml` file.

```yaml
tasks:
  quota-check:
    skip: false                    # Optional: Skip this task entirely
    gpu_nodes: 1                  # Number of GPU nodes required
    eks:                          # EKS-specific configuration
      instance_type: "g5.4xlarge"
    aks:                          # AKS-specific configuration
      instance_type: "Standard_NV36ads_A10_v5"
```

### Global Parameters

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `skip` | boolean | `false` | No | When set to `true`, the entire task is skipped |
| `gpu_nodes` | integer | `1` | No | Number of GPU nodes required for deployment |

### EKS Configuration

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `instance_type` | string | `"g5.4xlarge"` | No | AWS instance type to check for availability |

### AKS Configuration

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `instance_type` | string | `"Standard_NV36ads_A10_v5"` | No | Azure instance type to check for availability |

## Examples

### Basic EKS Quota Check

```yaml
global:
  environment: eks

aws:
  region: "us-west-2"

tasks:
  quota-check:
    gpu_nodes: 2
    eks:
      instance_type: "g5.4xlarge"
```

### AKS Quota Check

```yaml
global:
  environment: aks

aks:
  subscription_id: "subscription-id"

tasks:
  quota-check:
    gpu_nodes: 1
    aks:
      instance_type: "Standard_NV36ads_A10_v5"
```

### Skip Quota Check

```yaml
global:
  environment: microk8s

tasks:
  quota-check:
    skip: true
```

## Output

The `quota-check` task returns a `Result` object. Currently, this task does not return specific output values but validates resource availability and logs quota information.

**Note:** This task is primarily used for validation and does not return structured output data.

## Supported Environments

- **EKS** - Amazon Elastic Kubernetes Service
- **AKS** - Azure Kubernetes Service
- **MicroK8s** - MicroK8s local cluster (quota check not required)
- **NVCF** - NVIDIA Cloud Functions (quota check not required)

**Note:** Quota checking is not implemented for MicroK8s and NVCF environments as these environments have different resource management models.

## Related Tasks

- `deploy-infra` - Infrastructure deployment
- `validate-system` - System validation
- `deploy-nvcf-function` - Application deployment
- `validate-application` - Application validation 