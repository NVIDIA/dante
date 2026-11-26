<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Deploy RMS Tests Task

## Overview

`deploy-rms-tests` verifies that the clean RMS revision, embedded test inputs, and immutable runner, RMS service, and device-environment image IDs still match `runtime.json`. It starts the device environment plus primary and switch mTLS RMS services from those image IDs and waits for Compose readiness. Each RMS process uses in-memory persistence; no database service is started. RMS reaches device endpoints through the shared management network. The test runner is not started.

Run `build-rms-tests` first. It prepares the local image aliases, pulling or building them when the shared image registry is enabled. Compose consumes the pinned image IDs without rebuilding. Deployment and failure diagnostics are streamed into the active DANTE task log for the Visualizer and retained in `deploy.log` and `deploy-diagnostics.log`.

With `global.environment: microk8s`, this task pulls cached device-environment
and focused Go runner images, builds only missing images from local sources,
and publishes their immutable digests to the MicroK8s registry. With no shared
image registry configured it preserves the original source-build behavior. The result contains both immutable image digests and the
embedded runtime digest. `validate-rms` uses those digests without rebuilding
or republishing images.

## Parameters

| Parameter | Type | Default | Required | Description |
|---|---|---|---|---|
| `image_registry.repository` | string | Inherits `global.image_registry.repository` | No | Shared registry base used to pull existing images and publish missing source builds. |
| `image_registry.tag` | string | Existing source version, then `0.0.1` | No | Optional common tag override. |
| `image_registry.images` | map | Inherits global overrides | No | Per-image `repository`, `path`, and `tag` overrides. |
| `skip` | boolean | `false` | No | Skip the task. |
| `runtime_dir` | string | `rms-test-runtime` | No | Workspace directory containing DANTE's staged RMS test runtime. |
| `rms_path` | string | - | Compose | Clean nv-rms checkout. |
| `rms_revision` | string | - | Compose | Required nv-rms commit or ref. |
| `rack_profile` | string | `vr_nvl72` | No | Rack profile. Only `vr_nvl72` is accepted. |
| `rack_index` | integer | `1` | No | Selected rack index, from 1 through 42. The rack identity fields must identify the same index. |
| `rack_label` | string | `lab-vera-rubin-rack-01` | No | Equipment label `lab-vera-rubin-rack-NN` for `rack_index`. |
| `rack_name` | string | `rack-01` | No | Rack name `rack-NN` for `rack_index`. |
| `rack_id` | string | rack 1 UUID | No | UUID `00000000-0000-4000-8000-NNNNNNNNNNNN` for `rack_index`. |
| `compose_project` | string | `dante-rms-test` | No | Compose project built by the build task. |
| `output_dir` | string | `rms-tests` | No | Directory containing `runtime.json`. |
| `platform` | string | `linux/arm64` | No | Image platform, `linux/arm64` or `linux/amd64`. |
| `timeout` | duration | `30m` | No | Maximum deployment and readiness duration. |
| `dante_source_path` | string | - | MicroK8s | Local DANTE Go module used to build the focused runner image. |
| `device_source_path` | string | - | MicroK8s | Clean local device-environment checkout. |
| `device_revision` | string | - | MicroK8s | Required device-environment commit. |

## Example

See the complete [RMS test lifecycle example](https://github.com/NVIDIA/dante/blob/main/orchestration/docs/examples/dsx/dante-rms-tests.yaml).

## Output

For Compose, the result records deployment status, project name, runtime
manifest, `deploy.log`, and `deploy-diagnostics.log`. For MicroK8s, the result
records the device revision, runtime digest, and published image digests.
