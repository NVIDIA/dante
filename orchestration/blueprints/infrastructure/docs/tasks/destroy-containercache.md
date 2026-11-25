# Destroy Container Cache Task

## Overview

The `destroy-containercache` task uninstalls the NVCF Container Cache Helm release and cleans up all associated resources from a Kubernetes cluster. This task removes the Helm release, deletes all PersistentVolumeClaims in the namespace, and waits for complete cleanup to ensure no resources are left behind.

This is the cleanup counterpart to the `deploy-containercache` task and is typically used when tearing down a BYOC environment or removing the container cache layer.

## Configuration

The `destroy-containercache` task configuration is defined under the `tasks.destroy-containercache` section of your `dante.yaml` file.

```yaml
tasks:
  destroy-containercache:
    skip: false                    # Optional: Skip this task entirely
    name: "containercache"         # Helm release name to uninstall
    namespace: "container-caching" # Kubernetes namespace
```

### Global Parameters

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `skip` | boolean | `false` | No | When set to `true`, the entire task is skipped |
| `name` | string | `"containercache"` | No | Name of the Helm release to uninstall |
| `namespace` | string | `"container-caching"` | No | Kubernetes namespace where the release was deployed |

**Note:** The default values align with the `deploy-containercache` task to ensure correct cleanup without additional configuration.

## Examples

### Basic Destruction

Minimal configuration using defaults:

```yaml
global:
  environment: "nvcf-byoc"

ngc:
  api_key: "nvapi-XXXXXXXX"
  org: "your-ngc-org"
  team: "your-ngc-team"

aws:
  region: "us-east-2"

tasks:
  destroy-containercache:
    name: "containercache"
    namespace: "container-caching"
```

### Custom Release and Namespace

Destroy a container cache with custom name and namespace:

```yaml
tasks:
  destroy-containercache:
    name: "my-containercache"
    namespace: "custom-caching"
```

### Skip Container Cache Destruction

```yaml
tasks:
  destroy-containercache:
    skip: true
```

### Full Workflow Example

Typical usage in a destroy workflow:

```yaml
global:
  environment: "nvcf-byoc"

ngc:
  api_key: "nvapi-XXXXXXXX"
  org: "your-ngc-org"
  team: "your-ngc-team"

aws:
  region: "us-east-2"

workflows:
  destroy:
    - name: get-kube-config
    - name: destroy-containercache
    - name: destroy-ovonsm
    - name: remove-infra
    - name: destroy-k8s
```

## Task Operations

The `destroy-containercache` task performs the following operations:

1. **Helm Uninstall** - Uninstalls the Helm release from the specified namespace
2. **PVC Deletion** - Deletes all PersistentVolumeClaims in the namespace
3. **Cleanup Verification** - Waits up to 5 minutes for all PVCs to be completely removed
4. **Idempotent Behavior** - Gracefully handles cases where resources are already removed

## Idempotency

This task is designed to be idempotent and handles the following scenarios gracefully:

- **Release not found** - If the Helm release doesn't exist, the task logs a notice and continues
- **Namespace not found** - If the namespace is already deleted, the task treats it as success
- **No PVCs** - If there are no PVCs to delete, the task completes immediately

This allows the task to be safely re-run multiple times without errors.

## Output

The `destroy-containercache` task returns a `Result` object. Currently, this task does not return specific output values but performs cleanup operations and logs the results.

**Note:** This task is primarily used for cleanup and does not return structured output data.

## Timeouts and Verification

- **Helm Uninstall** - Uses default Helm timeout for uninstallation
- **PVC Removal Wait** - Waits up to 300 seconds (5 minutes) for PVCs to be deleted
- **Poll Interval** - Checks PVC status every 5 seconds during the wait

If PVCs are not removed within the timeout period, the task will fail with an error indicating which resources remain.

## Prerequisites

- A running Kubernetes cluster with kubeconfig available
- Helm release exists (or idempotent behavior will handle absence)
- Appropriate permissions to delete Helm releases and PVCs

## Running the Task

To run this task as part of a workflow:

```bash
dante run deploy --workspace ./dante.yaml --workflow destroy
```

Or run just this specific task:

```bash
dante run task --workspace ./dante.yaml --task destroy-containercache
```

## Supported Environments

- **NVCF BYOC** - NVIDIA Cloud Functions Bring Your Own Cluster
- **EKS** - Amazon Elastic Kubernetes Service
- **Generic Kubernetes** - Any Kubernetes cluster

## Troubleshooting

### PVCs Not Removing

If PVCs fail to remove within the timeout:

1. Check if any pods are still using the PVCs
2. Verify that the underlying storage provisioner is functioning
3. Manually inspect the PVCs for finalizers that may be blocking deletion

```bash
kubectl get pvc -n container-caching
kubectl describe pvc <pvc-name> -n container-caching
```

### Helm Release Not Found

If you see "Helm release not found" messages but the task succeeds, this is expected behavior when the release was already removed or never existed. The task is designed to be idempotent.

## Related Tasks

- `deploy-containercache` - Deploys the container cache Helm chart
- `deploy-k8s` - Kubernetes cluster deployment
- `destroy-k8s` - Kubernetes cluster destruction
- `remove-infra` - Infrastructure cleanup
- `destroy-ovonsm` - OVONSM deployment cleanup
- `destroy-gxcache` - GXCache deployment cleanup
