# Validate K8s Task

## Overview

The `validate-k8s` task is responsible for validating Kubernetes cluster resources and configuration. This task checks cluster capacity, resource availability, and ensures the cluster meets the requirements for NVIDIA Omniverse application deployment.

## Configuration

The `validate-k8s` task configuration is defined under the `tasks.validate-k8s` section of your `dante.yaml` file.

```yaml
tasks:
  validate-k8s:
    skip: false                    # Optional: Skip this task entirely
    kube_config: "~/.kube/config"  # Path to kubeconfig file
```

### Global Parameters

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `skip` | boolean | `false` | No | When set to `true`, the entire task is skipped |
| `kube_config` | string | `"~/.kube/config"` | No | Path to the kubeconfig file |

## Examples

### Basic K8s Validation

```yaml
global:
  environment: eks

tasks:
  validate-k8s:
    kube_config: "kubeconfig.yaml"
```

### Skip K8s Validation

```yaml
global:
  environment: noop

tasks:
  validate-k8s:
    skip: true
```

## Output

The `validate-k8s` task returns a `Result` object containing cluster resource information:

**Cluster Resource Information**

- `TotalvCPU` - Total vCPU capacity in the cluster
- `TotalMemoryGigs` - Total memory capacity in gigabytes
- `TotalGPUs` - Total GPU capacity in the cluster
- `MetalLBIPSpace` - MetalLB IP address space configuration

**Example Output:**
```yaml
Result:
  TotalvCPU: 32.0
  TotalMemoryGigs: 128.0
  TotalGPUs: 4.0
  MetalLBIPSpace: "192.168.1.240-192.168.1.250"
```

## Supported Environments

- **EKS** - Amazon Elastic Kubernetes Service
- **AKS** - Azure Kubernetes Service
- **MicroK8s** - MicroK8s local cluster
- **Generic K8s** - Generic Kubernetes cluster

## Related Tasks

- `deploy-k8s` - Kubernetes cluster deployment
- `validate-system` - System validation
- `deploy-nvcf-function` - Application deployment
- `get-kube-config` - Retrieve cluster configuration 