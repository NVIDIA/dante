<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Build RMS Tests Task

## Overview

`build-rms-tests` stages DANTE's embedded RMS test runtime and generates the 42-rack VR NVL72 topology from deterministic rack, address, and device formulas. It validates a clean, pinned nv-rms checkout and builds the RMS service image without changing the source checkout. DANTE does not clone or fetch nv-rms. The configured revision must already exist in the local checkout and resolve to its `HEAD`.

With `image_registry` enabled, the task first pulls all three configured images.
Only missing images are built and published. Authentication, network, and platform
errors stop the task. Cache hits need no source checkout; fallback builds require
clean pinned source paths. The keys are `rms-test-service`,
`rms-test-device-environment`, and `rms-test-runner`, with default image names
`rms-test-service`, `rms-test-device-environment`, and `dante-local-run`, respectively. RMS and device tags default to the first 12 characters of a pinned
source commit; the runner defaults to `0.0.1`. The task records immutable local
image IDs and the embedded runtime/procedure/configuration digests in `runtime.json`.

Without an image registry, the original local-image behavior remains: prebuild
`dante-local-run:latest` and `rms-test-device-environment:local`, then this task
builds only RMS. The environment variables `DANTE_RMS_TEST_RUNNER_IMAGE`,
`RMS_TEST_DEVICE_ENVIRONMENT_IMAGE`, and `RMS_TEST_RMS_IMAGE` select local aliases.


## Parameters

| Parameter | Type | Default | Required | Description |
|---|---|---|---|---|
| `image_registry.repository` | string | Inherits `global.image_registry.repository` | No | Shared registry base used to pull existing images and publish missing source builds. |
| `image_registry.tag` | string | Existing source version, then `0.0.1` | No | Optional common tag override. |
| `image_registry.images` | map | Inherits global overrides | No | Per-image `repository`, `path`, and `tag` overrides. |
| `skip` | boolean | `false` | No | Skip the task. |
| `runtime_dir` | string | `rms-test-runtime` | No | Workspace directory where DANTE stages its embedded RMS test runtime. |
| `dante_source_path` | string | - | Runner cache miss | DANTE Go module containing `cmd/rms-test-runner`. |
| `device_source_path` | string | - | Device cache miss | Clean Stratum source checkout. |
| `device_revision` | string | - | Device cache miss | Pinned Stratum commit. |
| `rms_path` | string | - | Yes | Clean nv-rms checkout. |
| `rms_revision` | string | - | Yes | Required nv-rms commit or ref. |
| `rack_profile` | string | `vr_nvl72` | No | Rack profile. Only `vr_nvl72` is accepted. |
| `rack_index` | integer | `1` | No | Selected rack index, from 1 through 42. The rack identity fields must identify the same index. |
| `rack_label` | string | `lab-vera-rubin-rack-01` | No | Equipment label `lab-vera-rubin-rack-NN` for `rack_index`. |
| `rack_name` | string | `rack-01` | No | Rack name `rack-NN` for `rack_index`. |
| `rack_id` | string | rack 1 UUID | No | UUID `00000000-0000-4000-8000-NNNNNNNNNNNN` for `rack_index`. |
| `compose_project` | string | `dante-rms-test` | No | Isolated Compose project name. |
| `output_dir` | string | `rms-tests` | No | Lifecycle logs and runtime metadata. |
| `platform` | string | `linux/arm64` | No | Image platform, `linux/arm64` or `linux/amd64`. |
| `timeout` | duration | `4h` | No | Maximum validation and build duration. |

## Example

See the complete [RMS test lifecycle example](https://github.com/NVIDIA/dante/blob/main/orchestration/docs/examples/dsx/dante-rms-tests.yaml).

Generate a standalone copy for inspection:

```bash
/path/to/dante/orchestration/blueprints/dsx/assets/scripts/generate-vr-nvl72-topology.sh \
  /tmp/vr_nvl72_42_racks.yaml
```

## Output

The result records build status, the exact RMS revision, runtime, procedure, and configuration digests, `runtime.json`, and `build.log`. The runtime manifest pins the runner, RMS service, and device-environment image IDs used by deploy and validation.
