---
name: nico-health
description: Explain NICo environment or site health from observed API access, inventory, and resource dependencies. Use for health summaries, before/after checks, and readiness reviews; preserve evidence and coverage while keeping infrastructure inspection read-only.
---

<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Health

For a current health summary, resolve `PLUGIN_ROOT` two directories above this
skill and run the selected saved connection directly:

```sh
python3 "$PLUGIN_ROOT/scripts/nico_read.py" --connection NAME inspect health
```

For a question about current failures and support-ticket evidence, use
`inspect failures` instead. Add `--site 'EXACT NAME OR UUID'` only if the user
selected a site. Omit `--connection NAME` only to resolve a saved default/sole
connection. These commands cover sites, all machine and instance pages, and
machine health alerts, with explicit coverage, counts, and bounded issue details.
The failure report fetches history for one current failing resource; if none
exists it stops at current inventory. Do not turn that case into an old-error audit.
These are NICo site/machine/instance questions. Inspect LaunchLayer, VMaaS or
application health only when that scope is requested; a broad introductory phrase
like "observe my system" does not expand an explicit site/machine inventory request.

Use the report's workflow guidance for the explanation and its data for live
findings. Answer directly; do not reread the same inventory, inspect CLI source,
run connection discovery, or load other references for routine summaries. Missing
requested evidence or an actual failure can justify one targeted follow-up phase.
Answer the main question in concise bullets with inline public documentation links,
then minimal Live data. Use at most 180 prose words plus requested table rows.
Report healthy within the checked scope, issues found, or inconclusive as warranted.
The report includes the ordinary incident workflow; read diagnostic references
only when an actual anomaly needs explanation beyond that guidance. For no current
failures, explain future ticket evidence briefly, then finish with the current counts.
No local Markdown citations, separate limitations or repeated data. Qualify missing
coverage or freshness in the relevant fact. Omit hypothetical failure catalogs and
internal helper mechanics.

- Counts cover every collected row; samples do not establish absence. Incomplete
  reads, missing health and unknown timestamps remain explicit limits.
- Compare current states with history. Recovery has no established cause unless
  evidence gives one. Empty inventory is not an error by itself.
- Keep declared virtual/simulated hardware labels beside counts. NICo readiness
  does not prove OS boot, workload health or physical fabric programming.
- Credentials determine visibility. A connection failure is not unhealthy hardware.
  For a denied read, preserve the sanitized reason, including tenant/site association
  failures; do not guess the cause from HTTP status alone.
- Reuse prepared access in booth mode; do not repair connections during a question.
  For explicitly authorized operational work, follow [access recovery](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico/references/access-recovery.md).
- Health inspection does not authorize reboot, validation jobs, trust changes,
  allocations, infrastructure repair, or creating support tickets.

Use [diagnostics](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico/references/inventory-and-diagnostics.md) for an actual
anomaly needing more evidence, [observation helpers](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico/references/evidence.md)
for requested durable snapshots/diffs, and [connection setup](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico-connect/SKILL.md)
for adding/managing access. The shared [response guidance](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico/references/response-presentation.md)
applies. Monitoring is a separate request.
