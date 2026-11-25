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

For explicit API details, read [firmware RPCs and jobs](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/rms/references/firmware-api.md).
Source: [RMS firmware operations](https://docs.nvidia.com/rms/documentation/operations/firmware/).
