<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Build RMS Tests Task

## Overview

`build-rms-tests` stages DANTE's embedded RMS test runtime and generates the 42-rack VR NVL72 topology from deterministic rack, address, and device formulas. It validates a clean, pinned nv-rms checkout and builds the RMS service image without changing the source checkout. DANTE does not clone or fetch nv-rms. The configured revision must already exist in the local checkout and resolve to its `HEAD`.

The task does not build the runner image or device-environment image. Build `dante-local-run:latest` from `Dockerfile.dante` before running this task, or set `DANTE_RMS_TEST_RUNNER_IMAGE` to another local DANTE image containing `/bin/rms-test-runner`. The task resolves the runner and device-environment images before the build, builds the RMS service image, then resolves all three images to immutable IDs. Docker may pull base layers referenced by the embedded RMS Dockerfile, but DANTE never pulls RMS source. Build output is streamed into the active DANTE task log for the Visualizer and retained in `build.log`. The task records the RMS revision, all three image IDs, and SHA-256 digests for the embedded runtime, procedure, and generated VR NVL72 configuration in `runtime.json`.

## Parameters

| Parameter | Type | Default | Required | Description |
|---|---|---|---|---|
| `skip` | boolean | `false` | No | Skip the task. |
| `runtime_dir` | string | `rms-test-runtime` | No | Workspace directory where DANTE stages its embedded RMS test runtime. |
| `rms_path` | string | - | Yes | Clean nv-rms checkout. |
| `rms_revision` | string | - | Yes | Required nv-rms commit or ref. |
| `rack_profile` | string | `vr_nvl72` | No | Rack profile. Only `vr_nvl72` is accepted. |
| `rack_index` | integer | `1` | No | Selected rack index, from 1 through 42. The rack identity fields must identify the same index. |
| `rack_label` | string | `lab-vera-rubin-rack-01` | No | Equipment label `lab-vera-rubin-rack-NN` for `rack_index`. |
| `rack_name` | string | `rack-01` | No | Rack name `rack-NN` for `rack_index`. |
| `rack_id` | string | rack 1 UUID | No | UUID `00000000-0000-4000-8000-NNNNNNNNNNNN` for `rack_index`. |
| `compose_project` | string | `dante-rms-test` | No | Isolated Compose project name. |
| `output_dir` | string | `rms-tests` | No | Lifecycle logs and runtime metadata. |
| `timeout` | duration | `4h` | No | Maximum validation and build duration. |

## Example

See the complete [RMS test lifecycle example](https://github.com/NVIDIA/dante/blob/main/docs/examples/dsx/dante-rms-tests.yaml).

Generate a standalone copy for inspection:

```bash
/path/to/dante/scripts/generate-vr-nvl72-topology.sh \
  /tmp/vr_nvl72_42_racks.yaml
```

## Output

The result records build status, the exact RMS revision, runtime, procedure, and configuration digests, `runtime.json`, and `build.log`. The runtime manifest pins the runner, RMS service, and device-environment image IDs used by deploy and validation.
