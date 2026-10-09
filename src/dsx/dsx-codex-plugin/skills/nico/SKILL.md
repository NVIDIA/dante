---
name: nico
description: Inspect NVIDIA Infra Controller (NICo), explain instance and machine readiness, compare observed state, and carry out authorized infrastructure workflows. Use for NICo questions, diagnostics, capacity planning, and provisioning; specialized skills handle connection setup and the guided onboarding sequence.
---

<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# NICo

For a connected explanation or inventory question, run one focused inspection.
Resolve `PLUGIN_ROOT` two directories above this skill; use that absolute path
and the selected connection directly. Omit `--connection NAME` only to use the
saved default/sole connection. Do not search for the plugin or read connection files.

```sh
python3 "$PLUGIN_ROOT/scripts/nico_read.py" --connection NAME inspect TOPIC
```

| Question | TOPIC |
| --- | --- |
| Tenant accounts and site allocations | `tenants` |
| Tenant network allocations, ranges, VPCs | `network` |
| Bare-metal types, machine readiness, compute grants | `capacity` |
| Expected Machines and ingestion progress | `ingestion` |
| Machines hosting instances and tenant maintenance impact | `maintenance` |
| One machine's imaging/bring-up history | `bringup` |
| Site health, counts by state, machine health alerts | `health` |
| Current failing resources and support evidence | `failures` |
| VM service inventory and launch prerequisites | `vms` |
| LaunchLayer per-tenant instance limits | `quotas` |

Add `--site 'EXACT NAME OR UUID'` only for a requested site; otherwise inspect all
visible sites. Service reports retain their own saved tenant/deployment scope.
The command follows pagination, reuses authentication and reads, joins by actual
IDs, and returns task-specific fields plus a curated workflow and source references.
It uses the same bounded NICo/LaunchLayer/VMaaS REST readers. Its `guidance` is
sufficient for the ordinary workflow explanation; do not reread its references
unless the user asks for exact APIs or detail beyond that guidance.

Answer after this report. Extra reads are justified only by a specific requested
fact absent from it or an actual unresolved failure. Do not run `list`/`batch`
to repeat the report, inspect script source/help, or research historical errors
when current inventory answers the question. For a genuine missing fact, use
one targeted follow-up phase. The report explicitly distinguishes complete
collections, aggregated counts, bounded detail samples, and missing fields.
Never infer absence from partial coverage or a sample.

Use 150–250 words plus a compact table for ordinary combined workflow/inventory
questions; a requested deep dive can use 350–500. Include all requested facts,
not every evidence field. Use names in the answer, IDs only for disambiguation or
a selected diagnostic resource. Lead with the live result; explain the workflow
briefly. No unsolicited commands, repeated coverage paragraphs, or next-step offers.
Keep virtual/simulated hardware labels beside site counts. An API Ready state
is not proof of guest health, physical hardware, or a recovery cause.
The shared [response guidance](references/response-presentation.md) applies.

## Other tasks and deeper references

For a single collection, use `nico_read.py --connection NAME list RESOURCE`
(`--full` includes omitted nested fields); for related raw inventories use
`batch RESOURCE... --full`. REST paths are relative, e.g. `machine/ID`, with
`rest PATH --all` for collections, not `/v2/org/...` paths.
Use stdout for ordinary answers; preserve artifacts only when requested or when
a durable workflow requires them. A new fresh-state question requires fresh reads.

| Task beyond ordinary inspection | Reference |
| --- | --- |
| Add/manage deployment connections | [Connection setup](../nico-connect/SKILL.md) |
| Tenant identity, invite/accept commands or execution | [Tenant setup](references/tenant-setup.md) |
| Authorized allocation/network/instance provisioning | [Provisioning](references/provisioning.md), [guided workflow](../nico-onboarding/SKILL.md) |
| Detailed host ingestion/trust/recovery | [Host ingestion](references/host-ingestion.md) |
| Diagnostic evidence or before/after artifacts | [Evidence helpers](references/evidence.md), [diagnostics](references/inventory-and-diagnostics.md) |
| Exact REST commands, schemas or version discrepancy | [REST access](references/rest-access.md), [sources](references/api.md), [command examples](references/command-examples.md) |
| Explicit release/reset | [Undo onboarding](../nico-onboarding-undo/SKILL.md) |

A question does not authorize provisioning or identity initialization. Some
current-provider/tenant GETs initialize identities; these are excluded from the
observational reader. Match writes to existing user authorization, verify readiness,
and keep the durable workflow journal for execution. Reuse prepared access in booth
mode; only repair connections when requested. For authorized operational work,
follow [access recovery](references/access-recovery.md) if needed.
