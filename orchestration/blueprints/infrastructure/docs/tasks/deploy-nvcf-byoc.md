# Deploy NVCF BYOC Task

## Overview

The `deploy-nvcf-byoc` task is responsible for deploying NVIDIA Cloud Functions (NVCF) Bring Your Own Cluster (BYOC) infrastructure components. This task deploys the necessary operators and services to an existing Kubernetes cluster to enable NVCF functionality on customer-managed infrastructure.

## Configuration

The `deploy-nvcf-byoc` task configuration is defined under the `tasks.deploy-nvcf-byoc` section of your `dante.yaml` file.

```yaml
tasks:
  deploy-nvcf-byoc:
    cluster_id: string
    cluster_service_key: string
    region: us-west-1
    skip: false
```

### Parameters

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `cluster_id` | string | - | Yes | The ID of the cluster to use |
| `cluster_service_key` | string | - | Yes | The service key of the cluster to create |
| `region` | string | `us-west-1` | No | AWS region for the cluster |
| `skip` | boolean | `false` | No | When set to `true`, the task is skipped |

## Prerequisites

- **Existing Kubernetes Cluster**: A running Kubernetes cluster with appropriate resources
- **Kubeconfig**: Access to the cluster via kubeconfig (typically set up by `get-kube-config` task)
- **NGC API Key**: Required for accessing NVCF BYOC Helm charts and NGC APIs
- **NGC Organization**: Required for NVCA operator configuration
- **Cluster ID**: Pre-registered cluster ID from NVCF console
- **Cluster Service Key**: Service key for the registered cluster

## Components Deployed

The task deploys the following components to your cluster:

1. **CSI Driver SMB** (v1.12.0): Storage prerequisites for NVCF
2. **GPU Operator** (v25.3.1): Core GPU functionality including drivers and device plugins
3. **NVCA Operator** (v1.15.7): NVCF BYOC operator for managing NVCF workloads
4. **Vault** (v0.28.0): Secrets management for secure credential handling

## Examples

### Basic BYOC Deployment

```yaml
global:
  environment: nvcf-byoc

ngc:
  api_key: "nvapi-XXXXXXXX"
  org: "your-ngc-org"
  team: "your-ngc-team"

k8s:
  kube_config: "/path/to/kubeconfig"

tasks:
  deploy-nvcf-byoc:
    cluster_id: "AAAAAAAA-BBBB-CCCC-DDDD-EEEEEEEEEEEE"
    cluster_service_key: "nvapi-0000000000000000000000000000000000000000000000000000000000000000"
    region: "us-west-1"
```

### Complete Workflow with EKS

```yaml
global:
  environment: nvcf-byoc

aws:
  access_key: "AKIAIOSFODNN7EXAMPLE"
  secret_key: "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY"
  region: "us-west-2"

ngc:
  api_key: "nvapi-XXXXXXXX"
  org: "your-ngc-org"

workflows:
  deploy:
    - name: deploy-k8s
    - name: get-kube-config
    - name: deploy-nvcf-byoc
    - name: validate-k8s

tasks:
  deploy-k8s:
    # ... EKS configuration ...

  deploy-nvcf-byoc:
    cluster_id: "AAAAAAAA-BBBB-CCCC-DDDD-EEEEEEEEEEEE"
    cluster_service_key: "nvapi-0000000000000000000000000000000000000000000000000000000000000000"
    region: "us-west-2"
```

## Output

The `deploy-nvcf-byoc` task currently does not return specific output values. The deployment status can be verified using the `validate-k8s` task.

## Behavior

1. **Helmfile Deployment**: Uses an embedded Helmfile specification to deploy all components
2. **NGC Authentication**: Configures NGC credentials for accessing private Helm repositories
3. **Operator Configuration**: Configures the NVCA operator with cluster ID, service key, and NCA ID
4. **Node Affinity Patching**: Applies node affinity patches to optimize pod scheduling across availability zones
5. **Sequential Deployment**: Ensures components are deployed in the correct order with proper dependencies

## Troubleshooting

### Common Issues

**Cluster ID or Service Key Invalid**
- Verify the cluster is registered in the NVCF console
- Ensure the service key has not expired
- Check that the NGC organization matches the cluster registration

**Helm Chart Access Denied**
- Verify NGC API key has access to NVCF BYOC Helm charts
- Check NGC organization and team permissions

**GPU Operator Fails to Deploy**
- Ensure cluster has GPU-enabled nodes
- Verify kernel version compatibility with GPU drivers
- Check node taints and tolerations

## Related Tasks

- `deploy-k8s` - Kubernetes cluster deployment (typically runs before this task)
- `get-kube-config` - Retrieves kubeconfig for cluster access
- `validate-k8s` - Validates cluster health after deployment
- `setup-infra` - Legacy task that includes BYOC deployment (deprecated for BYOC use cases)

## Migration from setup-infra

If you are currently using `setup-infra` with BYOC configuration, migrate to this task:

**Before:**
```yaml
tasks:
  setup-infra:
    byoc:
      cluster_id: "AAAAAAAA-BBBB-CCCC-DDDD-EEEEEEEEEEEE"
      cluster_service_key: "nvapi-..."
      region: "us-west-1"
```

**After:**
```yaml
tasks:
  deploy-nvcf-byoc:
    cluster_id: "AAAAAAAA-BBBB-CCCC-DDDD-EEEEEEEEEEEE"
    cluster_service_key: "nvapi-..."
    region: "us-west-1"
```

## Additional Resources

- [NVCF BYOC Documentation](https://docs.nvidia.com/cloud-functions/)
- [NGC Console](https://nvcf.ngc.nvidia.com/)
- [Register a BYOC Cluster](https://nvcf.ngc.nvidia.com/settings/register)
