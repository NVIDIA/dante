# destroy-nico-rest

Stops DANTE-owned REST endpoint forwards and the restricted Kubernetes status
proxy, uninstalls the NICo REST and Temporal releases, performs the repository's
optional Keycloak cleanup, and removes their namespaces. The embedded NICo UI
requires no separate cleanup because it is served by the Visualizer process.
The Kubernetes status proxy is signaled only when its PID, process start time,
UID, process group, command, port, and unique launch marker match DANTE's
port-specific ownership state. Stale or mismatched state is removed without
signaling the referenced process.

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
    source_path: /home/username1/nico/infra-controller-fork-dante-lab
```
