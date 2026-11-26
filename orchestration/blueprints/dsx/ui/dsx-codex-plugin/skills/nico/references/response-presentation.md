<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Clear DSX responses

## Ordinary questions

Start directly with concise bullets answering the main question. For combined how-to/inventory
questions, explain the workflow before the data. Usually 3–5 short bullets suffice;
use at most 180 prose words, or 350 for an explicitly requested deep dive.
Link public documentation inline in a relevant answer bullet.

Finish with **Live data**: only the requested results, in brief bullets or a compact
table. Preserve requested rows, relationships and facts; aggregate large healthy
groups where individual rows were not requested. Use names instead of long IDs.
Keep observation times, pagination and query details in evidence unless requested.
No separate Limitations, Notes, Sources or recap sections. If a missing fact or
failed read changes the conclusion, qualify that bullet or data cell once.
Omit generic disclaimers, helper mechanics, completion preambles and repeated data.
Evidence-processing rules are internal checks, not product workflow steps to teach.
Do not narrate successful coverage, unknown hardware provenance, or registry/credential
mechanics unless the user asks about them or they change the answer. Keep live facts
in Live data; stop after its last requested fact without a recap or qualification paragraph.

Use the loaded skill's documented `nico_read.py inspect TOPIC` with the selected
connection. Use its returned workflow bullets for the ordinary explanation,
preserving their meaning and adding the supplied public documentation link.
Read it once, then answer; one focused follow-up is justified only for a requested
fact absent from the report or an actual failure. Do not repeat successful reads
for formatting, search for the supplied plugin path, inspect CLI help/source, or
load unrelated skills/services. Stdout is sufficient evidence; no file is required.
An ordinary how-to question does not require a reference read before the inspection.

Ordinary answer layout (blank line before each list or table):

```text
- Answer/workflow point with an inline public documentation link.
- Next answer/workflow point.

**Live data**

- Requested result, or a compact table when several rows are needed.
```

## Complete requested live inspection

Every connected question requires fresh bundled-reader observations; the focused
inspection composes the correct product readers. Documentation or a profile alone
is not live evidence. Preserve each service's scope. Explicit offline questions
can omit reads. If access fails, retain useful evidence and state the concrete gap.

Use explicit totals in `data`, not raw collection counts for a filtered category.
Counts include all collected rows; bounded detail samples do not establish absence.
Partial coverage cannot prove an empty inventory. Unknown health timestamps mean
unknown freshness. Current Ready states don't prove guest health or recovery cause.
No dashboard links, frontend discovery, route checking or JavaScript inspection.

## Booth conversations

Reuse prepared access; questions do not start connection repair, installation or
provisioning. Report failures without trying setup. Include declared virtual/simulated
hardware labels where relevant; missing labels never establish physical hardware.
Use returned timestamps when time is requested. Never expose credentials or raw connection files.

## Ground how-to guidance in the connected stack

Explain who performs the workflow and what success looks like, using relevant live
examples. State necessary identities/roles briefly. Teaching does not authorize
writes or initializing identities. Do not audit every prerequisite or check versions
for a general explanation. For authorized execution, use the relevant workflow's
gates and [detailed operational guidance](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico/references/operator-presentation.md).

## Show commands only when requested

For explicit API examples, read [command examples](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico/references/command-examples.md) and the
relevant operation reference. Use actual REST contracts, placeholder credentials,
and recorded filters/pagination. Do not execute examples or repeat writes.

## Sources

Use descriptive Markdown links to the supplied public documentation HTTPS URLs.
Local skill/reference files are agent instructions, not user-facing citations.
Do not invent public equivalents of local filenames or link schemas as how-to docs.
Place links in the main answer before Live data. Cite general architecture as
context only, not as documentation of a product-specific API contract.
Use the supplied URLs directly; no extra read or web lookup just to add a citation.
Requested artifact handoffs may link their actual files separately.
