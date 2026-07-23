# Destroy NVCF Control Plane Task

## Overview

The `destroy-nvcf-control-plane` task removes all NVIDIA Cloud Functions (NVCF) control plane components from a Kubernetes cluster. This task orchestrates the cleanup of Helm releases and Kubernetes resources deployed by the `deploy-nvcf-control-plane` task.

## Configuration

The `destroy-nvcf-control-plane` task configuration is defined under the `tasks.destroy-nvcf-control-plane` section of your `dante.yaml` file.

```yaml
tasks:
  destroy-nvcf-control-plane:
    skip: false
```

### Parameters

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `skip` | boolean | `false` | No | Skip this task entirely |

## Examples

### Basic Control Plane Cleanup

```yaml
global:
  environment: eks

aws:
  region: "us-west-2"

tasks:
  destroy-nvcf-control-plane:
    skip: false

workflows:
  cleanup:
    - name: destroy-nvcf-control-plane
```

### Skip Control Plane Cleanup

```yaml
tasks:
  destroy-nvcf-control-plane:
    skip: true
```

## Behavior

The task performs the following cleanup operations in reverse deployment order:

1. **Uninstall Helm Releases** in the following order:
   - Notary Service (`helm-nvcf-notary-service` from `nvcf` namespace)
   - gRPC Proxy (`helm-nvcf-grpc-proxy` from `nvcf` namespace)
   - Invocation Service (`helm-nvcf-invocation-service` from `nvcf` namespace)
   - API (`helm-nvcf-api` from `nvcf` namespace)
   - ESS API (`helm-nvcf-ess-api` from `ess` namespace)
   - SIS (`helm-nvcf-sis` from `sis` namespace)
   - API Keys (`helm-nvcf-api-keys` from `api-keys` namespace)
   - NATS (`helm-nvcf-nats` from `nats-system` namespace)
   - OpenBao (`helm-nvcf-openbao-server` from `vault-system` namespace)
   - Cassandra (`helm-nvcf-cassandra` from `cassandra-system` namespace)

2. **Clean Up Namespaces** (if they exist and are empty)

## Cluster Existence Check

This task includes automatic cluster existence validation:

- Checks if the Kubernetes cluster exists via `results.GetKubeConfig.ClusterExists`
- If cluster does not exist, the task returns early without error
- This prevents failures when running destroy workflows on already-deleted infrastructure

## Default Release Names and Namespaces

| Component | Helm Release Name | Namespace |
|-----------|-------------------|-----------|
| Cassandra | `helm-nvcf-cassandra` | `cassandra-system` |
| OpenBao | `helm-nvcf-openbao-server` | `vault-system` |
| NATS | `helm-nvcf-nats` | `nats-system` |
| API Keys | `helm-nvcf-api-keys` | `api-keys` |
| SIS | `helm-nvcf-sis` | `sis` |
| ESS API | `helm-nvcf-ess-api` | `ess` |
| API | `helm-nvcf-api` | `nvcf` |
| Invocation Service | `helm-nvcf-invocation-service` | `nvcf` |
| gRPC Proxy | `helm-nvcf-grpc-proxy` | `nvcf` |
| Notary Service | `helm-nvcf-notary-service` | `nvcf` |

## Output

The task does not produce any output results but logs progress for each cleanup operation.

## Error Handling

- If a Helm release is not found, the task continues with the next component
- If cluster credentials are unavailable, the task skips gracefully
- Errors during uninstallation are logged but don't stop the cleanup process
- The task attempts to remove all components even if some fail

## Supported Environments

- **EKS** - Amazon Elastic Kubernetes Service
- **AKS** - Azure Kubernetes Service
- **Generic K8s** - Any Kubernetes cluster

## Prerequisites

Before running this task:

1. Kubernetes cluster access (via `get-kube-config` task)
2. Helm CLI available
3. kubectl access configured

## Best Practices

1. **Run after application cleanup**: Destroy applications before control plane
2. **Check for active workloads**: Ensure no functions are running
3. **Backup data**: If needed, backup Cassandra data before destruction
4. **Review logs**: Check logs to verify all components were removed

## Related Tasks

- `deploy-nvcf-control-plane` - Deploy control plane components
- `destroy-k8s` - Remove the underlying Kubernetes cluster
- `get-kube-config` - Retrieve cluster credentials
- `remove-infra` - Remove application workloads

## Example Workflow

Complete cleanup workflow:

```yaml
global:
  environment: eks

workflows:
  cleanup:
    - name: get-kube-config
    - name: remove-infra
    - name: destroy-nvcf-control-plane
    - name: destroy-k8s
```

This ensures proper cleanup order: applications first, then control plane, then infrastructure.

