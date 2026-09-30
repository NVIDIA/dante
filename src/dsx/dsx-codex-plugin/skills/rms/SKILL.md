---
name: rms
description: Explain NVIDIA Rack Management Service operations, firmware, and gRPC APIs.
---

<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# RMS

Use [RMS documentation](https://docs.nvidia.com/rms/) and release-matched [protobuf contracts](https://github.com/dsx-ai-factory/nv-rms-client/tree/main/proto). Read [firmware](references/firmware.md) for maintenance questions. RMS uses gRPC; Redfish/NVUE APIs do not constitute an RMS REST API.

For connected questions and follow-ups, follow [live reading](../nico/references/reading.md) for NICo context. RMS state requires a separately verified RMS interface; NICo access does not provide one. Report missing access without repair. Questions authorize inspection only.

Check business failures and per-node/child-job outcomes; an accepted job is not completion. After restart, missing in-memory jobs cannot prove nothing changed.

Keep explanations to 150–250 words. Finish with **Resources** listing the specific documentation/protobuf and verified [nico-ui links](../nico/references/ui-links.md). Show commands only when requested; never invent RMS REST endpoints.
