---
name: nico-health
description: Report scoped NICo health, readiness, and changes from observed evidence.
---

<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# NICo health

Resolve the selected deployment using [live reading](../nico/references/reading.md). Query with `../../scripts/nico_read.py`; follow-ups require current reads too. Use prepared access in booth mode; report access failures without setup or repair. Outside booth mode, use [access recovery](../nico/references/access-recovery.md) only within authorized setup scope.

Inspect requested sites, machines and instances. Follow pagination and collect details/status history for anomalies. Use [diagnostics](../nico/references/inventory-and-diagnostics.md) for resource semantics, or [evidence helpers](../nico/references/evidence.md) for requested snapshots/comparisons. Read only relevant sections. Check resource dependencies when readiness is in question. Do not launch validation or remediate infrastructure.

Report **healthy within checked scope**, **issues found**, or **inconclusive**, with observation time, scope and material coverage limits. Failed, stale, missing and partial checks never count as passes. Empty inventory may be valid; compare with stated expectations. API access does not prove fleet health; Ready does not prove OS boot. Diagnose a 403 from its safe reason, including tenant/site association failures.

Answer in 150–250 words unless more detail is requested. Finish with **Resources**: relevant official documentation and verified nico-ui object links. Show commands only when requested.

Use the [UI route table](../nico/references/ui-links.md). Give the narrow next diagnostic for each finding. Monitoring and remediation require their own user request.
