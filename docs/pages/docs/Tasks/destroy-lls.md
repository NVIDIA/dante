# Destroy LLS Task

## Overview

The `destroy-lls` task uninstalls the Large Language Streaming (LLS) VM Operator from a Kubernetes cluster and cleans up associated AWS resources. This task performs a comprehensive cleanup including VMDeployments, security groups, Helm releases, PVCs, and namespaces.

## Configuration

The `destroy-lls` task configuration is defined under the `tasks.destroy-lls` section of your `dante.yaml` file.

```yaml
tasks:
  destroy-lls:
    skip: false
    name: "vm-operator"
    namespace: "rp-vm-operator"
    cluster_name: ""
```

## Configuration Parameters

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `skip` | boolean | `false` | No | When set to `true`, the entire task is skipped |
| `name` | string | `"vm-operator"` | No | Name of the Helm release to uninstall |
| `namespace` | string | `"rp-vm-operator"` | No | Namespace where LLS is deployed |
| `cluster_name` | string | `""` | No | Cluster name for resource cleanup (used to find security groups) |

## Examples

### Basic LLS Destruction

```yaml
global:
  defaults:
    cluster_name: "my-lls-cluster"

tasks:
  destroy-lls: {}
```

### Custom Release Name and Namespace

```yaml
tasks:
  destroy-lls:
    name: "my-vm-operator"
    namespace: "custom-namespace"
    cluster_name: "my-cluster"
```

### Skip LLS Destruction

```yaml
tasks:
  destroy-lls:
    skip: true
```

## Prerequisites

- **Deployed LLS**: The LLS Helm release must exist in the cluster
- **Kubeconfig**: Valid kubeconfig (typically from `get-kube-config` task)
- **AWS Credentials**: Valid AWS credentials for security group cleanup
- **Cluster Access**: Sufficient permissions to delete Kubernetes resources

## How It Works

The `destroy-lls` task performs the following operations:

1. **Cluster Existence Check**: Verifies the cluster exists (skips if not)
2. **VMDeployment Deletion**: Deletes the VMDeployment custom resource
3. **VMDeployment Wait**: Waits up to 2 minutes for VMDeployment to be fully deleted
4. **AWS Resource Cleanup**: VM operator sidecars handle cleanup of:
   - EC2 instances
   - Network interfaces
   - EBS volumes
   - Load balancers
   - Target groups
5. **Security Group Cleanup**: Deletes security groups tagged with `lls:cluster-name`
6. **Helm Uninstall**: Uninstalls the LLS Helm release
7. **PVC Cleanup**: Best-effort deletion of PVCs in the namespace
8. **Namespace Deletion**: Deletes the LLS namespace

### VMDeployment Deletion

The task first deletes the VMDeployment CR with the hardcoded name `rp-vm-deployment`. This triggers the VM operator to clean up all managed AWS resources:

- EC2 instances created for GPU workloads
- Security groups for VM communication
- Network interfaces attached to VMs
- EBS volumes for VM storage

### Security Group Cleanup

After VMDeployment deletion, the task searches for and deletes security groups tagged with:

- **Tag Key**: `lls:cluster-name`
- **Tag Value**: The cluster name from configuration

This ensures any security groups created by the VM operator are properly removed.

**Note**: Ideally, the VM Operator sidecar should handle this cleanup automatically. This is a temporary measure until that functionality is fully implemented.

## Output

The `destroy-lls` task returns an empty `Result` object.

## Behavior

### Cluster Existence Check

If the `get-kube-config` task was run prior to this task and determined the cluster doesn't exist, the `destroy-lls` task will skip execution with a notice message:

```
Cluster does not exist, skipping destroy-lls
```

This prevents errors when destroying infrastructure that has already been removed.

### Error Handling

The task uses warn-level logging for most errors to allow cleanup to continue even if some resources are not found:

- VMDeployment deletion failure → warns and continues
- VMDeployment wait timeout → warns and continues
- Security group cleanup failure → warns and continues
- Helm uninstall failure → warns and continues
- PVC deletion failure → silent (best-effort)
- Namespace deletion failure → warns and continues

This design ensures that the task attempts all cleanup operations even if some fail.

### Resource Discovery

After successful VMDeployment deletion, the task logs:

```
VMDeployment successfully deleted, AWS resources cleaned up
```

## Dependencies

- **get-kube-config**: Recommended to run first to check cluster existence
- **AWS Client**: Required for security group cleanup
- **kubectl**: Used for Kubernetes resource operations

## Related Tasks

- `deploy-lls` - Deploy LLS to the cluster
- `destroy-k8s` - Destroy the entire Kubernetes cluster
- `destroy-nvcf-function` - Destroy NVCF functions using LLS
- `get-kube-logs` - Collect logs before destroying

## Typical Workflows

### Destroy LLS Before Cluster

```yaml
workflows:
  destroy:
    - name: get-kube-config
    - name: destroy-nvcf-function
    - name: destroy-lls
    - name: destroy-k8s
```

### Cleanup Without Cluster Destruction

```yaml
workflows:
  cleanup-lls:
    - name: get-kube-config
    - name: destroy-lls
```

## Troubleshooting

### Common Issues

1. **VMDeployment Not Found**: If the VMDeployment doesn't exist, the task warns and continues.
2. **VMDeployment Stuck Deleting**: The operator may have issues cleaning up AWS resources. Check operator logs.
3. **Security Groups Not Deleted**: Ensure `cluster_name` is correctly configured to match the tag value.
4. **Security Groups In Use**: Security groups may fail to delete if still attached to running instances.
5. **Permission Denied**: Ensure AWS credentials have permissions to delete security groups.

### Debug Tips

- Check VMDeployments: `kubectl get vmdeployments -n rp-vm-operator -o yaml`
- Check operator logs: `kubectl logs -n rp-vm-operator -l app=vm-operator`
- Check AWS resources:
  ```bash
  # List EC2 instances
  aws ec2 describe-instances --filters "Name=tag:lls:cluster-name,Values=<cluster-name>"
  
  # List security groups
  aws ec2 describe-security-groups --filters "Name=tag:lls:cluster-name,Values=<cluster-name>"
  ```
- Check namespace status: `kubectl get namespace rp-vm-operator -o yaml`
- Check for stuck finalizers: `kubectl get vmdeployments -n rp-vm-operator -o yaml | grep finalizers`

### Manual Cleanup

If the task fails or resources are stuck, you can manually clean up:

```bash
# Delete VMDeployment
kubectl delete vmdeployments rp-vm-deployment -n rp-vm-operator --force --grace-period=0

# Delete security groups (find by tag)
aws ec2 describe-security-groups \
  --filters "Name=tag:lls:cluster-name,Values=<cluster-name>" \
  --query "SecurityGroups[*].GroupId" \
  --output text | xargs -n1 aws ec2 delete-security-group --group-id

# Uninstall Helm release
helm uninstall vm-operator -n rp-vm-operator

# Delete namespace
kubectl delete namespace rp-vm-operator --force --grace-period=0
```

### VMDeployment Deletion Timeout

If VMDeployment deletion times out (after 2 minutes), check:

1. **Operator Health**: Ensure operator pods are running and healthy
2. **AWS Resources**: Check if EC2 instances are stuck terminating
3. **Finalizers**: Check if finalizers are blocking deletion
4. **IAM Permissions**: Verify the operator has permissions to delete AWS resources

## Best Practices

1. **Run get-kube-config First**: Always run `get-kube-config` before destroy tasks to check cluster existence
2. **Set cluster_name**: Ensure `cluster_name` is set for proper security group cleanup
3. **Wait for Completion**: The task waits for resources to be deleted; don't interrupt the process
4. **Check AWS Console**: After running the task, verify no orphaned resources remain in AWS
5. **Use in Workflows**: Include destroy tasks in workflows for consistent teardown procedures
6. **Destroy Functions First**: Destroy NVCF functions before destroying LLS to prevent orphaned functions

## Timing Considerations

- **VMDeployment Deletion**: Waits up to 2 minutes (120 seconds)
- **Poll Interval**: Checks every 5 seconds for resource deletion
- **AWS Cleanup**: May take several minutes for EC2 instances to terminate

The actual cleanup time depends on:
- Number of EC2 instances managed by the operator
- AWS API response times
- Network conditions
- Security group dependencies

