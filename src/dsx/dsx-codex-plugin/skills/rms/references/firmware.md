<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Firmware maintenance

Use this reference for firmware how-to questions, including when public web reads
are unavailable. It summarizes the public sources reviewed on 2026-09-29; it is
not a device-specific maintenance runbook. For execution, use the deployed RMS
release and the hardware vendor's compatibility and activation requirements.

## Explain the workflow

1. Select the affected hardware and maintenance window. Use NICo to understand
   tenant/workload impact when relevant; coordinate workload evacuation before
   disruptive work. Do not imply RMS automatically drains NICo workloads.
2. Read installed firmware with RMS node/rack inventory. The result identifies
   component versions, health, and update eligibility.
3. Select compatible artifacts. For a stored firmware object, register its
   manifest and wait for `available` before applying it. Alternatively, direct
   updates accept component targets. Activation and sequencing depend on hardware.
4. Submit the scoped update and track its job. Reconcile per-node admission
   failures and child-job outcomes before retrying a batch.
5. Read firmware inventory again to check the intended versions. Check hardware
   health, then NICo readiness and the affected workload before returning capacity
   to service. Firmware completion alone is not workload recovery.

For an ordinary explanation, teach those steps in product terms. Include RPC
names only when they clarify an API question. RMS client access and compatible
firmware are prerequisites for execution; missing live access does not prevent
explaining this documented process. Only show actual installed versions after
reading them from the selected system.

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
