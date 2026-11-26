# Get Kube Config Task

## Overview

The `get-kube-config` task is responsible for retrieving and configuring Kubernetes cluster access credentials. This task supports various cloud providers and cluster types, providing the necessary configuration for subsequent Kubernetes operations. It also validates that clusters exist before attempting to retrieve credentials, enabling safe destroy workflows.

## Configuration

The `get-kube-config` task configuration is defined under the `tasks.get-kube-config` section of your `dante.yaml` file.

```yaml
tasks:
  get-kube-config:
    skip: false                    # Optional: Skip this task entirely
    cluster_name: "my-cluster"     # Name of the cluster
    gpu_nodes: 1                  # Number of GPU nodes
    output_kubeconfig: "kubeconfig.yaml"  # Output path for kubeconfig
    resource_owner_email: "user@example.com"  # Resource owner email
    skip_apply: false             # Skip applying the configuration
    eks:                          # EKS-specific configuration
      omniverse_stack: "kas"
      use_lbm: false
      base_domain: "example.com"
    aks:                          # AKS-specific configuration
      resource_group_name: "my-resource-group"
      base_domain: "example.com"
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
| `cluster_name` | string | - | No | Name of the Kubernetes cluster |
| `gpu_nodes` | integer | `1` | No | Number of GPU nodes in the cluster |
| `output_kubeconfig` | string | `"kubeconfig.yaml"` | No | Path to the output kubeconfig file |
| `resource_owner_email` | string | - | No | Email of the resource owner |
| `skip_apply` | boolean | `false` | No | Skip applying the kubeconfig configuration |

### EKS Configuration

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `omniverse_stack` | string | `"kas"` | No | Omniverse stack name (kas or ovonsm) |
| `use_lbm` | boolean | `false` | No | Use Load Balancer Manager |
| `base_domain` | string | - | No | Base domain for the cluster |

### AKS Configuration

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `resource_group_name` | string | - | Yes | Azure Resource Group name |
| `base_domain` | string | - | No | Base domain for the cluster |
| `subscription_id` | string | - | Yes | Azure Subscription ID |
| `tenant_id` | string | - | Yes | Azure Tenant ID |
| `client_id` | string | - | Yes | Azure Client ID |
| `client_secret` | string | - | Yes | Azure Client Secret |
| `cluster_name` | string | - | Yes | Name of the AKS cluster |

## Examples

### Basic EKS Configuration

```yaml
global:
  environment: eks

aws:
  region: "us-west-2"

tasks:
  get-kube-config:
    cluster_name: "my-eks-cluster"
    gpu_nodes: 2
    output_kubeconfig: "kubeconfig.yaml"
    resource_owner_email: "admin@example.com"
    eks:
      omniverse_stack: "kas"
      use_lbm: false
      base_domain: "example.com"
```

### AKS Configuration

```yaml
global:
  environment: aks

aks:
  subscription_id: "subscription-id"

tasks:
  get-kube-config:
    cluster_name: "my-aks-cluster"
    gpu_nodes: 1
    output_kubeconfig: "aks-kubeconfig.yaml"
    resource_owner_email: "admin@example.com"
    aks:
      resource_group_name: "my-resource-group"
      base_domain: "example.com"
      subscription_id: "subscription-id"
      tenant_id: "tenant-id"
      client_id: "client-id"
      client_secret: "client-secret"
      cluster_name: "my-aks-cluster"
```

### Skip Kubeconfig Retrieval

```yaml
global:
  environment: noop

tasks:
  get-kube-config:
    skip: true
```

## Output

The `get-kube-config` task returns a `Result` object containing cluster configuration information:

**Result Structure:**
```yaml
GetKubeConfig:
  KubeConfig: "kubeconfig.yaml"
  ClusterName: "my-cluster"
  ClusterExists: true
```

**Fields:**

| Field | Type | Description |
|-------|------|-------------|
| `KubeConfig` | string | Path to the kubeconfig file |
| `ClusterName` | string | Name of the cluster |
| `ClusterExists` | boolean | Indicates if the cluster exists in the cloud provider |

## Cluster Existence Checking

The task performs cluster existence validation for cloud-managed clusters:

**AWS/EKS:**

- Runs `aws eks describe-cluster` to verify the cluster exists
- Handles `ResourceNotFoundException` gracefully
- Sets `ClusterExists: false` if cluster is not found

**Azure/AKS:**

- Runs `az aks show` to verify the cluster exists
- Handles `ResourceNotFound` errors gracefully
- Sets `ClusterExists: false` if cluster is not found

**MicroK8s/Generic K8s:**

- Assumes cluster exists (local or pre-existing clusters)
- Always sets `ClusterExists: true`

## Behavior with Non-Existent Clusters

When a cluster does not exist:

1. The task completes successfully without error
2. Sets `ClusterExists: false` in the result
3. Skips kubeconfig file generation
4. Downstream tasks check `ClusterExists` and skip gracefully:
   - All `destroy-*` tasks will return early without error
   - All `validate-*` tasks will return early without error
   - All `remove-*` tasks will return early without error
   - Deploy tasks proceed normally (they create resources)

This behavior enables safe destroy workflows that won't fail if infrastructure has already been removed.

## Usage in Workflows

### Typical Deploy Workflow

```yaml
workflows:
  deploy:
    - name: deploy-k8s           # Creates cluster
    # get-kube-config is called automatically by deploy-k8s
    - name: deploy-nvcf-function   # Uses GetKubeConfig result
```

**Note:** The `deploy-k8s` task automatically calls `get-kube-config` at the end, so you typically don't need to call it explicitly in deploy workflows.

### Typical Destroy Workflow

```yaml
workflows:
  destroy:
    - name: get-kube-config      # Checks if cluster exists
    - name: remove-infra   # Skips if ClusterExists=false
    - name: destroy-k8s          # Destroys cluster
```

### Standalone Kubeconfig Retrieval

```yaml
workflows:
  get-config:
    - name: get-kube-config
```

Useful when you need to refresh kubeconfig credentials for an existing cluster.

## Supported Environments

- **EKS** - Amazon Elastic Kubernetes Service
- **AKS** - Azure Kubernetes Service
- **MicroK8s** - MicroK8s local cluster
- **NVCF-BYOC** - NVIDIA Cloud Functions Bring Your Own Cluster (uses EKS)

## Related Tasks

- `deploy-k8s` - Kubernetes cluster deployment (automatically calls this task)
- `deploy-nvcf-function` - Application deployment
- `validate-system` - System validation
- `destroy-k8s` - Kubernetes cluster cleanup
- `remove-infra` - Application removal
