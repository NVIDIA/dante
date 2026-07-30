# destroy-nico-rest

Uninstalls the NICo REST and Temporal releases, performs the repository's optional Keycloak cleanup, and removes their namespaces.

## Parameters

| Parameter | Type | Default | Description |
| --- | --- | --- | --- |
| `skip` | boolean | `false` | Skip the task. |
| `confirm` | boolean | `false` | Required acknowledgement for destructive cleanup. |
| `source_path` | string | none | Remote NICo deployment source. Uses `configure-nico` output when omitted. |
| `wait_timeout_seconds` | integer | `300` | Maximum release and namespace deletion wait. |

## Example

```yaml
tasks:
  destroy-nico-rest:
    confirm: true
    source_path: /home/devtech1/nico/infra-controller-fork-dante-lab
```
