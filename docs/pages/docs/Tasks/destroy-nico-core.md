# destroy-nico-core

Uninstalls the NICo Core Helm release from the remote cluster.

## Parameters

| Parameter | Type | Default | Description |
| --- | --- | --- | --- |
| `skip` | boolean | `false` | Skip the task. |
| `confirm` | boolean | `false` | Required acknowledgement for destructive cleanup. |
| `wait_timeout_seconds` | integer | `300` | Maximum Helm uninstall wait. |

## Example

```yaml
tasks:
  destroy-nico-core:
    confirm: true
```
