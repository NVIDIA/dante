<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# destroy-stratum-sim

Stops DANTE's retained local SSH forward, stops the DANTE-owned Spark-loopback
Kubernetes port-forward, and removes the dedicated StratumSIM namespace. The
task refuses to delete an existing namespace unless its ownership label is
`app.kubernetes.io/managed-by=DANTE`.

The task does not delete the StratumSIM image from the Spark registry, so a
subsequent deployment can reuse the cached image layers.

## Parameters

| Parameter | Type | Default | Required | Description |
|---|---|---:|:---:|---|
| `skip` | boolean | `false` | No | Skip cleanup when `true`. |
| `confirm` | boolean | `false` | Yes | Must be `true` before cleanup runs. |
| `namespace` | string | `stratumsim` | No | DANTE-owned namespace to remove. |
| `service` | string | `stratumsim` | No | Service used to identify the managed target-host forward. |
| `service_port` | integer | `8088` | No | Service port used by that forward. |
| `remote_forward_port` | integer | `18089` | No | Spark-loopback forward to stop. |
| `wait_timeout_seconds` | integer | `300` | No | Namespace deletion timeout. |

## Results

| Field | Description |
|---|---|
| `namespace` | Namespace checked by the task. |
| `removed` | Whether the DANTE-owned namespace was removed. |

## Example

```yaml
tasks:
  destroy-stratum-sim:
    run_when: always
    confirm: true

workflows:
  destroy-stratum-sim-only:
    - destroy-stratum-sim
```
