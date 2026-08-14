<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Configure NICo Registry Trust Task

## Overview

`configure-nico-registry-trust` installs a K3s `registries.yaml` on the current
node. Run it independently on every Spark. HTTP transport must be explicitly
enabled and is intended only for an isolated lab.

## Parameters

| Parameter | Type | Default | Required | Description |
|---|---|---|---|---|
| `skip` | boolean | `false` | No | Skip this task |
| `endpoint` | string | — | Yes | Registry `host:port` |
| `insecure` | boolean | `false` | No | Use explicit HTTP transport |
| `ca_file` | string | — | No | Registry certificate-authority file |
| `target_path` | string | `/etc/rancher/k3s/registries.yaml` | No | K3s registry file |
| `use_sudo` | boolean | `true` | No | Install with `sudo` |
| `restart_k3s` | boolean | `false` | No | Restart K3s after installation |

## Example

```yaml
tasks:
  configure-nico-registry-trust:
    endpoint: spark-devtech1:5000
    insecure: true
```

## Output

The result records the endpoint, installed path, and restart state.
