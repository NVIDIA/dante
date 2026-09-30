---
name: dsx-demo
description: Show the DSX booth question picker or start guided NICo onboarding.
---

<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# DSX demo

For a menu, run `python3 ../../scripts/dsx_demo.py --output /absolute/task-owned/dsx-demo-picker.html` relative to this skill. Pass the selected `--connection` and optional `--site`. Return the helper's visualization reference on its own line in the final response, then stop. Do not read the generated HTML. Rendering needs no live access. If rendering fails, use `--list`.

For direct onboarding, follow [nico-onboarding](../nico-onboarding/SKILL.md).

For a submitted question or follow-up, follow its product skill and [live reading](../nico/references/reading.md). Use prepared access, preserve scope, and query the operational deployment. Keep explanations brief and technically grounded; finish with documentation and verified nico-ui links in **Resources**. For REST follow-ups, show curl equivalents of the actual reader requests, including filters, pagination, and failures. Keep credentials private. Questions authorize inspection only.
