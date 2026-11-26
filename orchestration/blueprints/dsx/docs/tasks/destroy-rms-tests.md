<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Destroy RMS Tests Task

## Overview

For the local Compose workflow, `destroy-rms-tests` removes containers, networks, and volumes owned by the configured Compose project. It preserves `runtime.json` so `validate-rms` can verify and reuse the pinned runner, RMS service, and device-environment images on a later retry. Cleanup uses the staged runtime named by `runtime.json` when that runtime is still present. If the recorded runtime directory was removed or DANTE now embeds a different runtime, cleanup stages the current embedded runtime and still removes the Compose project by its configured name. Cleanup output is streamed into the active DANTE task log for the Visualizer and retained in `destroy.log`.

For `global.environment: microk8s`, the task deletes the `rms-tests` Job and
`rms-test-config` ConfigMap from the configured namespace. It leaves the
standalone `deploy-rms` Helm release and published images in place. Configure
`run_when: always` so cleanup runs after test failures. Cleanup does not
require another task's result. Run `destroy-rms` afterward when the standalone
RMS Deployment is no longer needed.

## Parameters

| Parameter | Type | Default | Required | Description |
|---|---|---|---|---|
| `skip` | boolean | `false` | No | Skip the task. |
| `runtime_dir` | string | `rms-test-runtime` | No | Workspace directory containing DANTE's staged RMS test runtime. |
| `rms_path` | string | - | Yes | nv-rms checkout used by the lifecycle. |
| `rms_revision` | string | - | Yes | Expected nv-rms revision. |
| `rack_profile` | string | `vr_nvl72` | No | Rack profile. Only `vr_nvl72` is accepted. |
| `rack_index` | integer | `1` | No | Selected rack index, from 1 through 42. The rack identity fields must identify the same index. |
| `rack_label` | string | `lab-vera-rubin-rack-01` | No | Equipment label `lab-vera-rubin-rack-NN` for `rack_index`. |
| `rack_name` | string | `rack-01` | No | Rack name `rack-NN` for `rack_index`. |
| `rack_id` | string | rack 1 UUID | No | UUID `00000000-0000-4000-8000-NNNNNNNNNNNN` for `rack_index`. |
| `compose_project` | string | `dante-rms-test` | No | Exact Compose project to remove. |
| `output_dir` | string | `rms-tests` | No | Directory containing `runtime.json`. |
| `timeout` | duration | `10m` | No | Maximum cleanup duration. |
| `namespace` | string | `rms-tests` | No | MicroK8s namespace containing the test Job and ConfigMap. |

## Example

See the complete [RMS test lifecycle example](https://github.com/NVIDIA/dante/blob/main/orchestration/docs/examples/dsx/dante-rms-tests.yaml).

## Output

The result records Compose cleanup, project name, preserved runtime manifest path, and `destroy.log`.
