# destroy-nico-flow

Uninstalls NICo Flow and removes the `flow` namespace from the remote cluster.

## Parameters

| Parameter | Type | Default | Description |
| --- | --- | --- | --- |
| `skip` | boolean | `false` | Skip the task. |
| `confirm` | boolean | `false` | Required acknowledgement for destructive cleanup. |
| `wait_timeout_seconds` | integer | `300` | Maximum release and namespace deletion wait. |

## Example

```yaml
tasks:
  destroy-nico-flow:
    confirm: true
```
