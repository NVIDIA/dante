<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Validate RMS Task

## Overview

`validate-rms` uses DANTE's embedded Go runner to exercise RMS northbound APIs for VR NVL72. DANTE removes the prior Compose stack and volumes, starts fresh RMS processes with in-memory persistence, and runs all 109 test steps once. The switch sequence installs the NVUE API certificate, runs switch coverage through the switch mTLS RMS instance, configures the primary switch through RackManager V1, calls the RMS unset RPC, and checks the RackManagerV2 already-applied result and other switch coverage after NVUE API mTLS is disabled. Only `SWITCH_SERVICE_NVUE_API` changes mTLS state; SFTP, SSH, gNMI, and NMX-C retain their configured transports. The 17 procedure groups remain reporting boundaries within that single run.

The image tests use RMS `ListSwitchSystemImages` before and after `UpdateSwitchSystemImage`. The update RPC stages the image, installs it, and waits for switch reboot and recovery. The runner checks the completed job's install result and target build readback. Later image calls verify repeat behavior under NVUE mTLS and after mTLS removal. The runner does not upload directly to a switch.

The procedure omits the switch factory-reset RPCs because the selected device simulation does not implement their NVUE reset endpoints. It also omits `BatchCollectSwitchSpdmAttestationEvidence` because the selected NVOS simulation does not implement switch SPDM collection, and `ExecuteColdReboot` because the selected VR NVL72 rack does not provide the supported target hardware for that RPC.

For the local Compose workflow, the runner is packaged as a focused executable in the DANTE image. No external runner repository or second runner build system is required. Run `build-rms-tests` first, and provide the prebuilt `rms-test-device-environment:local` image. `validate-rms` verifies `runtime.json`, including the immutable runner, RMS service, and device-environment image IDs, removes the previous stack and volumes, and starts those images with `--no-build`; it does not invoke an image build or explicit pull. Batch firmware and switch-image operations must return exactly one asynchronous job for every requested node before polling begins. Fabric state readbacks must contain valid JSON and match the expected enabled state. Runner output is streamed into the active DANTE task log and retained in one test log. Missing results fail validation. On failure, `validate-rms` writes service logs to one diagnostics file and leaves the stack available until `destroy-rms-tests` runs. The example `test-rms` workflow always runs that cleanup task.

For `global.environment: microk8s`, `validate-rms` uses the pinned images from
the preceding `deploy-rms` and `deploy-rms-tests` results. It runs the same
procedure in a fresh Kubernetes Job without rebuilding images. The Job has one network
namespace for the device environment, setup, two RMS processes, and runner.
See the [MicroK8s workflow example](https://github.com/NVIDIA/dante/blob/dev/docs/examples/dsx/RMS_MICROK8S.md).

## Test groups

| Group | Targeted test scope | Targeted setup steps | Test steps |
|---|---|---:|---:|
| `rack-state-reset` | Rack state reset | 0 | 1 |
| `stateless-power-control` | Stateless power reads, transitions, and reset | 0 | 11 |
| `stateless-device-firmware-inventory` | Stateless device and firmware inventory | 0 | 3 |
| `inventory-registration-and-power` | Primary RMS inventory registration and power operations | 0 | 7 |
| `switch-mtls-setup` | Switch mTLS RMS inventory registration and NVUE certificate installation | 0 | 2 |
| `inventory-device-reads-with-mtls` | Inventory-backed device and power reads with NVUE mTLS | 4 | 6 |
| `firmware-inventory-with-mtls` | Compute, switch, and rack firmware inventory with NVUE mTLS | 4 | 3 |
| `compute-firmware-updates` | Compute firmware update operations | 2 | 5 |
| `switch-firmware-with-mtls` | Switch firmware and SFTP with NVUE mTLS | 4 | 5 |
| `switch-images-firmware-objects-with-mtls` | Switch system images and firmware objects with NVUE mTLS | 4 | 4 |
| `switch-fabric-with-mtls` | Switch fabric state with NVUE mTLS | 4 | 4 |
| `switch-telemetry-with-mtls` | Switch telemetry interface control with NVUE mTLS | 4 | 2 |
| `switch-rpc-coverage-with-mtls` | Repeat image update, fabric configuration, and telemetry while NVUE API mTLS is enabled | 4 | 9 |
| `switch-rpc-coverage-after-mtls-removal` | RackManager V1 configuration, NVUE API mTLS removal, then RackManagerV2 already-applied and other switch RPC checks through primary RMS | 8 | 13 |
| `switch-fabric-manager-v2` | Fabric Manager V2 validation, reconciliation, status, drift, and repair | 3 | 21 |
| `switch-password-rotation-without-mtls` | Password idempotence, rotation, recovery, failure, and convergence after NVUE API mTLS removal | 2 | 9 |
| `switch-credential-refresh-and-readback` | Refresh switch credentials, then verify firmware and image reads | 0 | 4 |

The groups contain all 66 procedure sections and 109 test steps. A complete run uses the state established by earlier procedure groups and does not add targeted setup steps. Set `test_group` to run one group against a fresh stack; the runner prepends that group's setup fixture so the group remains independently retryable. Setup steps are included in the selected run's total step count but do not change the procedure's 109-step total.

The example workspace sets `max_retries: 2` and `retry_duration: 10s` on `validate-rms`. A DANTE retry recreates the stack and reruns the complete selected procedure. For a targeted retry, set `test_group` to the failed group and run `validate-rms` again.

## Parameters

| Parameter | Type | Default | Required | Description |
|---|---|---|---|---|
| `image_registry.repository` | string | Inherits global repository | No | Shared registry base for reusable DSX images. |
| `image_registry.tag` | string | Source version, then `0.0.1` | No | Optional common image tag. |
| `image_registry.images` | map | Inherits global overrides | No | Per-image `repository`, `path`, and `tag` overrides. |
| `skip` | boolean | `false` | No | Skip the task. |
| `test_group` | string | empty | No | Procedure-defined group ID. Empty runs the complete grouped procedure once. |
| `runtime_dir` | string | `rms-test-runtime` | No | Workspace directory containing DANTE's staged RMS test runtime. |
| `rms_path` | string | - | Compose | Clean local nv-rms checkout. MicroK8s uses the preceding `deploy-rms` result. |
| `rms_revision` | string | - | Compose | Required local nv-rms commit or ref. MicroK8s uses the deployed commit. |
| `rack_profile` | string | `vr_nvl72` | No | Required rack profile. Only `vr_nvl72` is accepted. |
| `rack_index` | integer | `1` | No | Selected rack index, from 1 through 42. The rack identity fields must identify the same index. |
| `rack_label` | string | `lab-vera-rubin-rack-01` | No | Equipment label `lab-vera-rubin-rack-NN` for `rack_index`. |
| `rack_name` | string | `rack-01` | No | Rack name `rack-NN` for `rack_index`. |
| `rack_id` | string | rack 1 UUID | No | UUID `00000000-0000-4000-8000-NNNNNNNNNNNN` for `rack_index`. |
| `compose_project` | string | `dante-rms-test` | No | Isolated Docker Compose project name; ignored by MicroK8s. |
| `output_dir` | string | `rms-tests` | No | Directory containing runtime metadata and logs. |
| `timeout` | duration | `4h` | No | Maximum duration for the selected procedure. |
| `namespace` | string | `rms-tests` | No | MicroK8s namespace for the isolated test Job. |

## Example

See the complete [RMS test lifecycle example](https://github.com/NVIDIA/dante/blob/main/orchestration/docs/examples/dsx/dante-rms-tests.yaml).

Run all groups:

```bash
./src/dante/dante execute \
  --workspace /path/to/workspace \
  --config dante.yaml \
  --workflow validate
```

Run one group by setting `tasks.validate-rms.test_group` in `dante.yaml`, then run `validate-rms`:

```bash
./src/dante/dante execute \
  --workspace /path/to/workspace \
  --config dante.yaml \
  validate-rms
```

## Output

The result records every group and test-step result, exact source revisions, procedure and runtime configuration digests, and the task's test and diagnostic log paths. MicroK8s results also record the pinned RMS, device, and runner image digests. A dry-run records runner actions and never reports tests as passed.

Registry settings under `image_registry` inherit `global.image_registry`. Configure the same repository and image selections throughout the Compose build, deploy, and validation lifecycle so validation checks the pinned image IDs without requiring source checkout access on cache hits.
