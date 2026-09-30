---
name: launchlayer
description: Explain LaunchLayer APIs and workflows; inspect its connected services.
---

<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# LaunchLayer

Use `../../scripts/launchlayer_read.py` for relevant service state and `nico_read.py` for NICo context, including follow-ups. Follow [live reading](../nico/references/reading.md); use prepared access and report unavailable services without repair.

Read the relevant section of the [API guide](references/api.md), then only the operation and referenced types needed from its schema. LaunchLayer services have independent endpoints/authentication. Compute API owns requests; compute-provisioning includes bare-metal and virtual instances. Schema availability does not establish controller or guest readiness. Questions authorize reads only.

For integration context, consult [DSX Exchange](https://docs.nvidia.com/dsx-exchange/); cite the specific page used. Finish with relevant documentation and verified [nico-ui links](../nico/references/ui-links.md) in **Resources**. Keep explanations to 150–250 words; show commands only when requested.
