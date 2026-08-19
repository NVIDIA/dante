# destroy-nico-prerequisites

Runs `helm-prereqs/clean.sh` from the unified NICo deployment source after the application releases are removed.

!!! danger

    The upstream cleaner also removes cert-manager. Use
    `destroy-nico-cluster-state` when Kubernetes and an existing cert-manager
    installation must be preserved.

## Parameters

| Parameter | Type | Default | Description |
| --- | --- | --- | --- |
| `skip` | boolean | `false` | Skip the task. |
| `confirm` | boolean | `false` | Required acknowledgement for destructive cleanup. |
| `source_path` | string | none | Remote NICo deployment source. Uses `configure-nico` output when omitted. |

## Example

```yaml
tasks:
  destroy-nico-prerequisites:
    confirm: true
    source_path: /home/devtech1/nico/infra-controller-fork-dante-lab
```
