<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Clear DSX responses

## Ordinary questions

Lead with the live finding. Use compact inventory tables, then a short product
workflow and a source link. Keep ordinary prose to 150–180 words; an explicitly
requested deep dive can use 350. Preserve requested facts and material limits.
Use names, not repeated IDs. Omit helper mechanics, read transcripts, completion
preambles, unrequested API/RPC details, and recaps repeating the table.

Use the loaded skill's documented `nico_read.py inspect TOPIC` with the selected
connection. Its returned workflow is sufficient for the ordinary explanation.
Read it once, then answer; one focused follow-up is justified only for a requested
fact absent from the report or an actual failure. Do not repeat successful reads
for formatting, search for the supplied plugin path, inspect CLI help/source, or
load unrelated skills/services. Stdout is sufficient evidence; no file is required.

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
provisioning. Report failures without trying setup. Keep declared virtual/simulated
hardware labels beside site counts; missing labels mean unknown, not physical.
Use the returned observation time. Never expose credentials or raw connection files.

## Ground how-to guidance in the connected stack

Explain who performs the workflow and what success looks like, using relevant live
examples. State necessary identities/roles briefly. Teaching does not authorize
writes or initializing identities. Do not audit every prerequisite or check versions
for a general explanation. For authorized execution, use the relevant workflow's
gates and [detailed operational guidance](operator-presentation.md).

## Show commands only when requested

For explicit API examples, read [command examples](command-examples.md) and the
relevant operation reference. Use actual REST contracts, placeholder credentials,
and recorded filters/pagination. Do not execute examples or repeat writes.

## Sources

Use a clickable Markdown source link: `[label](/absolute/path)` for local files,
`[label](https://...)` for supplied official docs. No `file://` or relative links.
Do not load a reference only to cite a source already supplied by the report.
