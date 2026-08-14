# destroy-nico-rest

Stops DANTE-owned REST endpoint forwards and the restricted Kubernetes status
proxy, uninstalls the NICo REST and Temporal releases, performs the repository's
optional Keycloak cleanup, and removes their namespaces. The embedded NICo UI
requires no separate cleanup because it is served by the Visualizer process.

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
