<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# destroy-nico-openapi

Removes the remote Swagger UI container and browser-mock assets created by
`deploy-nico-openapi`. The task refuses to remove a same-named container unless
it carries the DANTE NICo OpenAPI ownership label, and independently refuses to
remove an asset directory without its exact DANTE owner marker.

## Parameters

| Parameter | Type | Default | Required | Description |
|---|---|---:|:---:|---|
| `skip` | boolean | `false` | No | Skip cleanup when `true`. |
| `confirm` | boolean | `false` | Yes | Must be `true` before cleanup runs. |
| `container_name` | string | `dante-nico-openapi` | No | DANTE-owned remote Swagger UI container to remove. |

## Results

| Field | Description |
|---|---|
| `container_name` | Container name checked by the task. |
| `removed` | Whether the DANTE-owned container was removed. |

## Example

```yaml
tasks:
  destroy-nico-openapi:
    run_when: always
    confirm: true
    container_name: dante-nico-openapi-spark1

workflows:
  destroy-nico-openapi-only:
    - destroy-nico-openapi
```

The DANTE-side SSH listener ends when the DANTE process exits. On Spark, this
task owns only the labeled remote container and its marker-protected staged
asset directory.
