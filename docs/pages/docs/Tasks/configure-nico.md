# Configure NICo Task

## Overview

`configure-nico` validates a unified NVIDIA `infra-controller` checkout and publishes normalized values-file paths for the independent NICo deployment tasks.

## Parameters

| Parameter | Type | Default | Required | Description |
|---|---|---|---|---|
| `skip` | boolean | `false` | No | Skip configuration discovery |
| `source_path` | string | — | Yes | Unified `infra-controller` checkout |
| `config_directory` | string | `helm-prereqs/values` | No | Site-specific values directory |
| `require_all` | boolean | `true` | No | Require values for all supported NICo phases |

## Example

```yaml
tasks:
  configure-nico:
    source_path: ./infra-controller
    config_directory: ./infra-controller/helm-prereqs/values
```

## Output

The result contains the normalized checkout path and prerequisites, Core, REST, Flow, site-agent, and MetalLB values paths.
