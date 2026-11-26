# K8s Client

## Overview

The `k8s` client is responsible for managing Kubernetes cluster access and configuration. This client provides kubectl functionality for interacting with Kubernetes clusters across various cloud providers and local environments.

## Configuration

The `k8s` client configuration is defined under the `k8s` section of your `dante.yaml` file.

```yaml
k8s:
  kubeconfig_path: "~/.kube/config"  # Path to kubeconfig file
```

### Parameters

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `kubeconfig_path` | string | - | No | Path to the kubeconfig file for cluster access |

## Examples

### Basic K8s Configuration

```yaml
k8s:
  kubeconfig_path: "~/.kube/config"
```

### Custom Kubeconfig Path

```yaml
k8s:
  kubeconfig_path: "./kubeconfig.yaml"
```

### Multiple Cluster Configuration

```yaml
k8s:
  kubeconfig_path: "./clusters/production-kubeconfig.yaml"
```

### Environment-Based Configuration

```yaml
k8s:
  # kubeconfig_path loaded from KUBECONFIG environment variable
```

## Environment Variables

The `k8s` client can be configured using Kubernetes environment variables:

- `KUBECONFIG` - Path to the kubeconfig file
- `KUBE_CONFIG_PATH` - Alternative path to kubeconfig file

## Authentication Methods

The `k8s` client supports multiple authentication methods:

1. **Kubeconfig File** - Use standard kubeconfig file
2. **Environment Variables** - Use KUBECONFIG environment variable
3. **Service Account** - Use Kubernetes service account tokens
4. **Cloud Provider Authentication** - Use cloud provider authentication (AWS IAM, Azure AD)

## Kubeconfig File Structure

The kubeconfig file contains cluster, user, and context information:

```yaml
apiVersion: v1
kind: Config
clusters:
- name: my-cluster
  cluster:
    server: https://kubernetes.example.com
    certificate-authority-data: <base64-encoded-ca-cert>
contexts:
- name: my-context
  context:
    cluster: my-cluster
    user: my-user
current-context: my-context
users:
- name: my-user
  user:
    client-certificate-data: <base64-encoded-cert>
    client-key-data: <base64-encoded-key>
```

## Usage

The `k8s` client is used by tasks that require Kubernetes cluster access:

- **deploy-nvcf-function** - Application deployment to Kubernetes
- **validate-k8s** - Kubernetes cluster validation
- **get-kube-logs** - Pod log collection
- **validate-system** - System validation via Kubernetes
- **remove-infra** - Application removal from Kubernetes

## Supported Cluster Types

- **EKS** - Amazon Elastic Kubernetes Service
- **AKS** - Azure Kubernetes Service
- **GKE** - Google Kubernetes Engine
- **MicroK8s** - MicroK8s local cluster
- **Generic K8s** - Standard Kubernetes clusters
- **OpenShift** - Red Hat OpenShift clusters

## Cluster Access Methods

### EKS Cluster Access

```bash
aws eks update-kubeconfig --name my-cluster --region us-west-2
```

### AKS Cluster Access

```bash
az aks get-credentials --resource-group my-resource-group --name my-cluster
```

### MicroK8s Cluster Access

```bash
microk8s config > ~/.kube/config
```

## Security Considerations

- **RBAC** - Use Role-Based Access Control for cluster access
- **Service Accounts** - Use service accounts for application authentication
- **Network Policies** - Configure network policies for pod communication
- **Secrets Management** - Store sensitive data in Kubernetes secrets

## Related Tasks

- `deploy-nvcf-function` - Application deployment
- `validate-k8s` - Cluster validation
- `get-kube-logs` - Log collection
- `validate-system` - System validation
- `remove-infra` - Application cleanup
