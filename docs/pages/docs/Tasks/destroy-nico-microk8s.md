# destroy-nico-microk8s

Resets the Dante-owned MicroK8s cluster on the remote Spark host. It can also
remove the MicroK8s snap, managed command wrappers, kubeconfig, and Dante
sysctl file.

Do not run this task against a shared or externally managed MicroK8s cluster.

## Parameters

| Parameter | Type | Default | Description |
| --- | --- | --- | --- |
| `skip` | boolean | `false` | Skip the task. |
| `confirm` | boolean | `false` | Required acknowledgement for destructive cleanup. |
| `reset` | boolean | `true` | Reset Kubernetes resources and destroy hostpath storage. |
| `remove_snap` | boolean | `false` | Remove the MicroK8s snap and Dante-managed local integration. |

## Example

```yaml
tasks:
  destroy-nico-microk8s:
    confirm: true
    reset: true
    remove_snap: false
```
