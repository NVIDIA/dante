# Deploy LLS Task

## Overview

The `deploy-lls` task deploys the Large Language Streaming (LLS) VM Operator into an existing Kubernetes cluster using Helm. The LLS VM Operator manages GPU-accelerated EC2 instances for running Omniverse streaming workloads on AWS, providing dynamic VM lifecycle management and integration with NVCF BYOC deployments.

## Configuration

The `deploy-lls` task configuration is defined under the `tasks.deploy-lls` section of your `dante.yaml` file.

```yaml
tasks:
  deploy-lls:
    cluster_name: "my-cluster"
    helm:
      repo: "https://helm.ngc.nvidia.com/nvidia"
      name: "vm-operator"
      version: "0.2.0-poc"
      namespace: "rp-vm-operator"
      chart: "aws-self-hosted-gvo"
      values: {}
    iam_role_arn: ""
    ngc_registry_key: ""
    registry_name: "nvcr.io/your-ngc-org"
    work_dir: "./lls"
    self_hosted:
      enabled: false
      rpc_registry_name: ""
      nlb_arns: []
    node_selector: {}
    hack_local_helm_chart: ""
```

## Configuration Parameters

### Global Parameters

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `cluster_name` | string | - | Yes | Name of the cluster to deploy the LLS into |
| `iam_role_arn` | string | `""` | No | ARN of the IAM role to use (auto-detected from deploy-k8s if empty) |
| `ngc_registry_key` | string | `""` | No | NGC registry key to use (falls back to global NGC API key if empty) |
| `registry_name` | string | `""` | Yes | Registry name for LLS images |
| `work_dir` | string | `"./lls"` | No | Local working directory where the chart is pulled and values.yaml is written |
| `node_selector` | map | `{}` | No | Node selector labels for pod scheduling (optional) |
| `hack_local_helm_chart` | string | `""` | No | HACK: Path to local helm chart directory to use instead of pulling from repository |

### Helm Configuration

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `helm.name` | string | `"vm-operator"` | No | Name of the Helm release |
| `helm.version` | string | `"1.0.0"` | No | Version of the LLS to deploy |
| `helm.namespace` | string | `"rp-vm-operator"` | No | Namespace to deploy into |
| `helm.chart` | string | `"aws-generic-vm-operator"` | No | Chart to deploy |
| `helm.repo` | string | `"https://helm.ngc.nvidia.com/nvidia"` | No | Helm repository URL |
| `helm.values` | map | `{}` | No | Values to merge with default values |

### Self-Hosted Configuration

Self-hosted mode is for deploying LLS in self-managed environments (not NGC-managed).

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `self_hosted.enabled` | boolean | `false` | No | Set to true for self-managed (self-hosted) LLS deployments |
| `self_hosted.rpc_registry_name` | string | `""` | Yes* | ECR registry name for RPC images (required when enabled). Example: `123456789012.dkr.ecr.us-west-2.amazonaws.com` |
| `self_hosted.nlb_arns` | list | `[]` | No | List of AWS Network Load Balancer ARNs to pass to the LLS operator |

*Required when `self_hosted.enabled` is `true`

## Examples

### Basic LLS Deployment

```yaml
global:
  environment: "nvcf-byoc"
  defaults:
    cluster_name: "my-lls-cluster"

ngc:
  org: "your-ngc-org"
  api_key: "nvapi-xxxxx"

aws:
  region: "us-west-2"

tasks:
  deploy-lls:
    helm:
      repo: "https://helm.ngc.nvidia.com/nvidia"
      name: "vm-operator"
      version: "0.2.0-poc"
      namespace: "rp-vm-operator"
      chart: "aws-self-hosted-gvo"
    ngc_registry_key: "nvapi-xxxxx"
```

### Self-Hosted LLS Deployment

```yaml
global:
  environment: "nvcf-byoc"
  defaults:
    cluster_name: "my-lls-cluster"

ngc:
  org: "your-ngc-org"
  api_key: "nvapi-xxxxx"

aws:
  region: "us-west-2"

tasks:
  deploy-lls:
    helm:
      repo: "https://helm.ngc.nvidia.com/nvidia"
      name: "vm-operator"
      version: "0.2.0-poc"
      namespace: "rp-vm-operator"
      chart: "aws-self-hosted-gvo"
      values:
        cluster:
          isSelfHosted: true
    self_hosted:
      enabled: true
      rpc_registry_name: "123456789012.dkr.ecr.us-west-2.amazonaws.com"
      nlb_arns:
        - "arn:aws:elasticloadbalancing:us-west-2:123456789012:loadbalancer/net/my-nlb/1234567890abcdef"
    ngc_registry_key: "nvapi-xxxxx"
```

### LLS with Custom Node Selector

```yaml
global:
  environment: "nvcf-byoc"
  defaults:
    cluster_name: "my-lls-cluster"

ngc:
  org: "your-ngc-org"
  api_key: "nvapi-xxxxx"

tasks:
  deploy-lls:
    helm:
      repo: "https://helm.ngc.nvidia.com/nvidia"
      name: "vm-operator"
      version: "0.2.0-poc"
      namespace: "rp-vm-operator"
      chart: "aws-self-hosted-gvo"
    node_selector:
      node-type: "compute"
      instance-type: "m5.4xlarge"
```

### Using Local Helm Chart (Development)

```yaml
global:
  environment: "nvcf-byoc"
  defaults:
    cluster_name: "my-lls-cluster"

tasks:
  deploy-lls:
    hack_local_helm_chart: "./gvo"
    helm:
      name: "vm-operator"
      namespace: "rp-vm-operator"
```

## Prerequisites

- **Kubernetes Cluster**: A running EKS cluster with appropriate IAM roles
- **NGC Credentials**: Valid NGC API key for pulling LLS container images
- **AWS Permissions**: IAM role with permissions to:
  - Create and manage EC2 instances
  - Create and manage Security Groups
  - Create and manage Network Load Balancers (for self-hosted)
  - Register targets with Target Groups
- **Kubeconfig**: Valid kubeconfig (typically from `get-kube-config` or `deploy-k8s` task)

## How It Works

The `deploy-lls` task performs the following operations:

1. **Namespace Creation**: Creates the target namespace and `nvcf-backend` namespace
2. **Secret Creation**: Creates NGC docker-registry secret for image pulls
3. **Helm Repository Setup**: Adds the LLS Helm repository with NGC authentication
4. **Validation**: Validates self-hosted configuration if enabled
5. **IAM Role Resolution**: Resolves IAM role ARN from config or deploy-k8s results
6. **NLB ARN Collection**: Collects Network Load Balancer ARNs from config and deploy-k8s results
7. **Chart Pull/Copy**: Downloads the Helm chart or copies from local directory
8. **Values Merge**: Merges user-provided values with defaults
9. **Helm Install**: Installs the chart and waits for deployment (10-minute timeout)
10. **Resource Initialization**: Waits 5 minutes for VM operator to create cloud resources
11. **Security Group Discovery**: Discovers and configures security groups for LLS cluster
12. **UDP Port Configuration**: Ensures port 5004 UDP ingress for self-hosted deployments
13. **VM Resource Discovery**: Inspects VMDeployment CRs for AWS resource identifiers
14. **Target Group Registration**: Registers EC2 instances with target groups (if available)

### Default Values

The task provides the following default Helm values:

- **Cluster Name**: From `cluster_name` configuration
- **Self-Hosted Mode**: From `self_hosted.enabled` configuration
- **IAM Role**: Auto-detected from deploy-k8s or explicitly configured
- **Load Balancer ARNs**: Merged from config and deploy-k8s results
- **Registry**: NGC registry with authentication
- **Node Selector**: Custom node placement (optional)

## Output

The `deploy-lls` task returns an empty `Result` object. The result is available to subsequent tasks via `WorkflowResults.DeployLls`.

### Resource Discovery

After deployment, the task discovers and logs:

- **Security Group IDs**: For the LLS cluster
- **EC2 Instance IDs**: For managed VMs
- **Load Balancer ARNs**: For the LLS operator
- **Target Group Health**: For registered instances

## Dependencies

- **get-kube-config** or **deploy-k8s**: Required to obtain kubeconfig
- **NGC Client**: Requires NGC credentials for registry access
- **AWS Client**: Required for security group and target group management

## Related Tasks

- `destroy-lls` - Uninstall LLS deployment and clean up AWS resources
- `deploy-k8s` - Deploy EKS cluster with LLS support
- `create-nvcf-function` - Create NVCF functions that use LLS
- `deploy-nvcf-function` - Deploy NVCF functions to LLS instances

## Troubleshooting

### Common Issues

1. **Missing RPC Registry Name**: Ensure `self_hosted.rpc_registry_name` is set when `self_hosted.enabled` is true
2. **Security Group Not Found**: Wait longer for VM operator to create cloud resources
3. **Image Pull Errors**: Verify NGC registry key is valid and has access to LLS images
4. **IAM Role Errors**: Ensure the IAM role has correct permissions for EC2 and ELB operations
5. **Target Group Registration Fails**: Verify target group ARN and instance IDs are valid

### Debug Tips

- Check the work directory for generated `values.yaml` to verify merged configuration
- Use `kubectl get vmdeployments -n rp-vm-operator -o yaml` to inspect VM resources
- Use `kubectl logs -n rp-vm-operator <operator-pod>` to check operator logs
- Use `aws ec2 describe-security-groups --filters "Name=tag:lls:cluster-name,Values=<cluster-name>"` to verify security group creation
- Check AWS console for EC2 instances created by the operator
- Verify port 5004 UDP ingress is configured for self-hosted deployments

### Timing Considerations

The task includes a 5-minute wait after Helm install to allow the VM operator to create AWS resources. If resources are not discovered:

- Check operator logs for errors
- Verify AWS credentials and permissions
- Ensure cluster name is correctly configured
- Check VMDeployment CR status for error messages
