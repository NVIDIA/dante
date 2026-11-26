<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# destroy-nico-stratum-sim

Implementation belongs to the optional integration under
`src/dante/tasks/dsx/stratumsim/` and `src/dante/pkg/dsx/stratumsim/`.
Removing that source plugin is separate from running this ownership-aware
resource teardown; see the client package's `README.md` for the removal checklist.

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
  destroy-nico-stratum-sim:
    run_when: always
    confirm: true

workflows:
  destroy-nico-stratum-sim-only:
    - destroy-nico-stratum-sim
```
