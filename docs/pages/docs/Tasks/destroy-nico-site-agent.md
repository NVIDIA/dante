# destroy-nico-site-agent

Uninstalls the NICo site-agent Helm release from the remote Spark host.

## Parameters

| Parameter | Type | Default | Description |
| --- | --- | --- | --- |
| `skip` | boolean | `false` | Skip the task. |
| `confirm` | boolean | `false` | Required acknowledgement for destructive cleanup. |
| `wait_timeout_seconds` | integer | `300` | Maximum Helm uninstall wait. |

## Example

```yaml
tasks:
  destroy-nico-site-agent:
    confirm: true
```
