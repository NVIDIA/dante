<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Deploy NICo Registry Task

## Overview

`deploy-nico-registry` creates or starts a persistent Docker Distribution
registry on the current host. It retains the data volume during normal cleanup.

## Parameters

| Parameter | Type | Default | Required | Description |
|---|---|---|---|---|
| `skip` | boolean | `false` | No | Skip this task |
| `name` | string | `nico-registry` | No | Registry container name |
| `image` | string | `registry:2` | No | Public registry image |
| `address` | string | — | Yes | Address reachable by every cluster node |
| `port` | integer | `5000` | No | Host registry port |
| `data_volume` | string | `nico-registry-data` | No | Persistent Docker volume |

## Example

```yaml
tasks:
  deploy-nico-registry:
    address: spark-devtech1
    port: 5000
```

## Output

The result records the container name, advertised endpoint, and whether the
container was newly created.
