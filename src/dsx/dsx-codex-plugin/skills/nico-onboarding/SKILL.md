---
name: nico-onboarding
description: Run or resume NICo’s ordered thirteen-step infrastructure onboarding guide.
---

<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# NICo onboarding

Follow [the thirteen UI steps](references/steps.md), starting at Step 1 for a bare invocation. Preserve narrower requested scope, selected connection/site and existing authorization. Optional fabric belongs between Steps 9 and 10. Plugin access setup belongs to [nico-connect](../nico-connect/SKILL.md).

Use [execution and resumption](references/execution.md) for the durable journal. Revalidate saved IDs and resume at the first unsatisfied gate. Read only the current step in [operations](references/operations.md); use [conversation](references/conversation.md) when a choice needs explanation. A how-to question uses [live reading](../nico/references/reading.md) without starting provisioning.

For each step:

1. Give its original number/title, chosen settings and practical effect. Discover eligible resources in the correct provider/tenant organization and site. Reuse only exact, verified dependencies.
2. Collect missing choices through [interactive input](../nico/references/interactive-prompts.md). Existing authorization and delegated choices permit progress; the guide itself grants no blanket write permission.
3. Execute the authorized action, save its accepted ID immediately, then check the documented readiness gate before dependent writes. After ambiguous writes, check for the resource before retrying. Retain partial progress on failure.
4. Report the actual result briefly; finish with **Resources** containing this step's official documentation, verified [nico-ui object links](../nico/references/ui-links.md), and journal when useful. Advance automatically when the gate passes.

Site registration/agent deployment are prerequisites. Expected Machine discovery creates Machines; do not POST another Site or Machine. Boot trust changes and reboots require separate authorization. Check actual networking type: FLAT skips address-space creation; advertised FNN support does not prove configured fabric. Keep credentials and boot content private.

Finish the requested scope through Step 13 unless blocked or cancelled. Distinguish accepted requests, Ready resources, BootCompleted and workload health. Keep unresolved state and the next check in the journal. Show commands only when requested.
