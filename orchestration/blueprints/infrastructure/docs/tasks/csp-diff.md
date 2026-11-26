# CSP Diff Task

## Overview

The `csp-diff` task is responsible for generating and analyzing differences in Cloud Service Provider (CSP) configurations. This task compares infrastructure configurations across different cloud providers and environments, providing detailed diff reports.

## Configuration

The `csp-diff` task configuration is defined under the `tasks.csp-diff` section of your `dante.yaml` file.

```yaml
tasks:
  csp-diff:
    skip: false                    # Optional: Skip this task entirely
    cluster_name: "my-cluster"     # Name of the cluster
    resource_owner_email: "user@example.com"  # Resource owner email
    eks:                          # EKS-specific configuration
      aws_region: "us-west-2"
      use_lbm: false
      base_domain: "example.com"
    aks:                          # AKS-specific configuration
      azure_region: "eastus"
      resource_group: "rg-aksdante"
      base_domain: "example.com"
      resource_owner_email: "user@example.com"
      subscription_id: "subscription-id"
      cluster_name: "my-aks-cluster"
```

### Global Parameters

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `skip` | boolean | `false` | No | When set to `true`, the entire task is skipped |
| `cluster_name` | string | - | No | Name of the cluster to analyze |
| `resource_owner_email` | string | `""` | No | Email of the resource owner |

### EKS Configuration

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `aws_region` | string | `"us-west-2"` | No | AWS region for the cluster |
| `use_lbm` | boolean | `false` | No | Use Load Balancer Manager |
| `base_domain` | string | - | No | Base domain for the cluster |

### AKS Configuration

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `azure_region` | string | `"eastus"` | No | Azure region for the cluster |
| `resource_group` | string | `"rg-aksdante"` | No | Azure Resource Group name |
| `base_domain` | string | - | No | Base domain for the cluster |
| `resource_owner_email` | string | `""` | No | Email of the resource owner |
| `subscription_id` | string | - | No | Azure Subscription ID |
| `cluster_name` | string | - | No | Name of the AKS cluster |

## Examples

### Basic CSP Diff Analysis

```yaml
global:
  environment: eks

tasks:
  csp-diff:
    cluster_name: "my-cluster"
    resource_owner_email: "admin@example.com"
    eks:
      aws_region: "us-west-2"
      use_lbm: false
      base_domain: "example.com"
```

### AKS CSP Diff Analysis

```yaml
global:
  environment: aks

tasks:
  csp-diff:
    cluster_name: "my-aks-cluster"
    resource_owner_email: "admin@example.com"
    aks:
      azure_region: "eastus"
      resource_group: "my-resource-group"
      base_domain: "example.com"
      subscription_id: "subscription-id"
      cluster_name: "my-aks-cluster"
```

### Skip CSP Diff Analysis

```yaml
global:
  environment: noop

tasks:
  csp-diff:
    skip: true
```

## Output

The `csp-diff` task returns a `Result` object containing diff analysis results:

**Diff Analysis Results**

- `RawDiff` - Raw diff output showing configuration differences

**Example Output:**
```yaml
Result:
  RawDiff: |
    --- a/terraform/main.tf
    +++ b/terraform/main.tf
    @@ -10,7 +10,7 @@
     resource "aws_instance" "example" {
       ami           = "ami-12345678"
    -  instance_type = "t3.micro"
    +  instance_type = "t3.small"
       tags = {
         Name = "example-instance"
       }
     }
```

## Supported Environments

- **EKS** - Amazon Elastic Kubernetes Service
- **AKS** - Azure Kubernetes Service

## Related Tasks

- `deploy-k8s` - Kubernetes cluster deployment
- `deploy-infra` - Infrastructure deployment
- `validate-system` - System validation
- `validate-k8s` - Kubernetes validation 
