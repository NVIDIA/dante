<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Firmware API details

For exact firmware API questions; [ordinary workflow](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/rms/references/firmware.md).

## API anchors

The [firmware operations guide](https://docs.nvidia.com/rms/documentation/operations/firmware/)
documents these operations:

- `GetNodeFirmwareInventory` / `GetRackFirmwareInventory`: installed components.
  `BatchGetFirmwareInventory` also accepts caller-supplied, unregistered nodes.
- `UpdateFirmware`: registered-node targets; `BatchUpdateFirmwareByNodeType`
  groups a rack's nodes by type. `BatchUpdateFirmware` accepts an explicit node set.
- `AddFirmwareObject`, `GetFirmwareObject`, `ListFirmwareObjects`, and
  `ApplyStoredFirmwareObject`: catalog and application of staged manifests.
  `ApplyFirmwareObject` accepts an ephemeral manifest.
- `GetFirmwareJobStatus`: update progress; `GetJobStatus` includes child results.

The [job model](https://docs.nvidia.com/rms/documentation/operations/overview/)
uses Queued, Running, Completed, and Failed states. A successful transport response
may contain business failure. An admitted batch can run some nodes while rejecting
others; inspect both admission results and final jobs. An active node cannot accept
another update. Job records are in memory and expire, so retain results needed for
maintenance history; a missing job after restart does not prove nothing happened.

The [artifact guide](https://docs.nvidia.com/rms/documentation/reference/firmware-sources/)
describes HTTP(S), Artifactory/JFrog, and local-file sources. RMS must be able to
read each artifact. Stored objects become available after downloads finish.
Use manifest checksums where supplied. Do not assume arbitrary storage protocols
or authentication schemes are supported.

Consult the [hardware support matrix](https://docs.nvidia.com/rms/documentation/reference/hardware-compatibility-list/)
and the [client protobuf contract](https://github.com/dsx-ai-factory/nv-rms-client/blob/main/proto/rack_manager.proto)
for a specific device or exact request. Preserve mTLS. Do not infer an RMS REST API,
a universal reboot sequence, or automatic rollback from this workflow.
