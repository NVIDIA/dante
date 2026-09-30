---
name: nico
description: Inspect NICo resources, explain infrastructure workflows, and diagnose readiness.
---

<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# NICo

Use `../../scripts/nico_read.py` for connected questions and follow-ups. Follow [live reading](references/reading.md) for selection, bounded output, and REST examples. Read relevant state in this turn; preserve connection, organization and site. In booth mode use prepared access and report failures without repairs. Explicit offline questions may use documentation alone.

Use one short workflow paragraph and one compact results table; 150–250 words unless more detail is requested. Finish with **Resources**: relevant official documentation and verified nico-ui object links. Show commands only when requested.

Read [UI routes](references/ui-links.md) before composing links. Resources must be clickable documentation/UI links, not local skill files. Consult only the needed reference:

- Tenants, roles, invitations: [tenant setup](references/tenant-setup.md).
- Machines, status history, failed instances: [diagnostics](references/inventory-and-diagnostics.md).
- Hardware ingestion: [host ingestion](references/host-ingestion.md).
- Allocations, networks, instances: [provisioning](references/provisioning.md).
- Documentation/version lookup: [sources](references/api.md).

Read the relevant section; never load `references/*.md`. Documentation describes capabilities; live reads establish current state. Incomplete inventory cannot prove absence. Accepted requests, Ready resources, and guest boot are distinct.

Use [health](../nico-health/SKILL.md) for health reports, [connect](../nico-connect/SKILL.md) for saved access, [CLI](../nico-cli/SKILL.md) for nicocli setup, and [onboarding](../nico-onboarding/SKILL.md) for authorized provisioning. Load these only when that task is requested. Product APIs and credentials remain separate; consult LaunchLayer, VMaaS, or RMS when their operations are needed. Questions do not authorize writes.
