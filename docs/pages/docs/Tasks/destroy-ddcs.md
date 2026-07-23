# Destroy DDCS Task

## Overview

The `destroy-ddcs` task uninstalls the Omniverse Distributed Data Caching System (DDCS) from a Kubernetes cluster using Helm. This task performs a clean uninstallation including removal of persistent volume claims to ensure complete cleanup of DDCS resources.

## Configuration

The `destroy-ddcs` task configuration is defined under the `tasks.destroy-ddcs` section of your `dante.yaml` file.

```yaml
tasks:
  destroy-ddcs:
    skip: false
    name: "ddcs"
    namespace: "ddcs"
```

## Configuration Parameters

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `skip` | boolean | `false` | No | When set to `true`, the entire task is skipped |
| `name` | string | `"ddcs"` | No | Name of the Helm release to uninstall |
| `namespace` | string | `"ddcs"` | No | Namespace where DDCS is deployed |

## Examples

### Basic DDCS Destruction

```yaml
tasks:
  destroy-ddcs: {}
```

### Custom Release Name and Namespace

```yaml
tasks:
  destroy-ddcs:
    name: "my-ddcs"
    namespace: "custom-namespace"
```

### Skip DDCS Destruction

```yaml
tasks:
  destroy-ddcs:
    skip: true
```

## Prerequisites

- **Deployed DDCS**: The DDCS Helm release must exist in the cluster
- **Kubeconfig**: Valid kubeconfig (typically from `get-kube-config` task)
- **Cluster Access**: Sufficient permissions to delete Helm releases and PVCs

## How It Works

The `destroy-ddcs` task performs the following operations:

1. **Cluster Existence Check**: Verifies the cluster exists (skips if not)
2. **Helm Uninstall**: Uninstalls the DDCS Helm release from the namespace
3. **PVC Deletion**: Deletes all persistent volume claims in the namespace
4. **PVC Removal Wait**: Waits up to 5 minutes for all PVCs to be fully removed
5. **Verification**: Confirms no PVCs remain in the namespace

### Why Delete PVCs?

DDCS uses persistent volumes to store cached data. When uninstalling DDCS, the PVCs are not automatically deleted by Helm (they have a `Retain` policy by default). This task explicitly deletes PVCs to:

- Free up EBS volumes in AWS
- Prevent orphaned storage resources
- Ensure clean environment for redeployment
- Reduce cloud costs

## Output

The `destroy-ddcs` task returns an empty `Result` object.

## Behavior

### Cluster Existence Check

If the `get-kube-config` task was run prior to this task and determined the cluster doesn't exist, the `destroy-ddcs` task will skip execution with a notice message:

```
Cluster does not exist, skipping destroy-ddcs
```

This prevents errors when destroying infrastructure that has already been removed.

### PVC Removal Verification

The task polls for PVC removal every 5 seconds for up to 5 minutes (300 seconds). If PVCs are not fully removed within this timeout, the task fails with an error to prevent incomplete cleanup.

## Dependencies

- **get-kube-config**: Recommended to run first to check cluster existence
- **kubectl**: Used for PVC operations

## Related Tasks

- `deploy-ddcs` - Deploy DDCS to the cluster
- `destroy-k8s` - Destroy the entire Kubernetes cluster
- `destroy-gxcache` - Destroy GxCache deployment
- `destroy-ucc` - Destroy Universal Content Cache

## Typical Workflows

### Destroy Application Components

```yaml
workflows:
  destroy-apps:
    - name: get-kube-config
    - name: destroy-ddcs
    - name: destroy-gxcache
    - name: destroy-ucc
```

### Full Teardown

```yaml
workflows:
  destroy-all:
    - name: get-kube-config
    - name: destroy-nvcf-control-plane
    - name: destroy-ddcs
    - name: destroy-gxcache
    - name: destroy-k8s
```

## Troubleshooting

### Common Issues

1. **Helm Release Not Found**: If the release doesn't exist, the task may fail. Use `skip: true` or ensure the release name matches the deployment.
2. **PVC Stuck in Terminating**: PVCs may be stuck if they're still in use by pods. Ensure all pods using the PVCs are deleted.
3. **Timeout Waiting for PVC Removal**: Increase the timeout or check for finalizers blocking PVC deletion.
4. **Permission Denied**: Ensure the kubeconfig has sufficient permissions to delete resources in the namespace.

### Debug Tips

- Check Helm releases: `helm list -n ddcs`
- Check PVCs: `kubectl get pvc -n ddcs`
- Check if PVCs are stuck: `kubectl describe pvc -n ddcs`
- Check for finalizers: `kubectl get pvc -n ddcs -o yaml | grep finalizers`
- Force delete stuck PVCs: `kubectl patch pvc <pvc-name> -n ddcs -p '{"metadata":{"finalizers":null}}'`

### Manual Cleanup

If the task fails or times out, you can manually clean up:

```bash
# Uninstall Helm release
helm uninstall ddcs -n ddcs

# Delete all PVCs
kubectl delete pvc --all -n ddcs

# Delete namespace (if desired)
kubectl delete namespace ddcs
```

## Best Practices

1. **Run get-kube-config First**: Always run `get-kube-config` before destroy tasks to check cluster existence
2. **Backup Data**: If you need the cached data, back up the PVCs before destroying
3. **Verify Cleanup**: After running the task, verify no resources remain in AWS (EBS volumes, etc.)
4. **Use in Workflows**: Include destroy tasks in workflows for consistent teardown procedures

