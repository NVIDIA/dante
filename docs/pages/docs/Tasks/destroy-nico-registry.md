# destroy-nico-registry

Removes the explicitly named Docker registry container on the remote Spark host and can remove its data volume for a clean rebuild.

## Parameters

| Parameter | Type | Default | Description |
| --- | --- | --- | --- |
| `skip` | boolean | `false` | Skip the task. |
| `confirm` | boolean | `false` | Required acknowledgement for destructive cleanup. |
| `name` | string | `nico-registry` | Exact registry container name. |
| `data_volume` | string | `nico-registry-data` | Exact registry data volume name. |
| `remove_data_volume` | boolean | `true` | Remove the persistent image data. |

## Example

```yaml
tasks:
  destroy-nico-registry:
    confirm: true
    name: nico-registry
    data_volume: nico-registry-data
    remove_data_volume: true
```
