<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Detailed response guidance for operational work

Apply this guidance to every DSX skill and to commentary as well as final answers.

## Explain the task the user asked about

Explain the workflow, who performs each main step, and what successful completion
looks like. For combined explanation/live questions, answer in concise workflow
bullets first with inline public documentation links, then minimal Live data.
Use at most 180 prose words, or 350 for an explicitly requested deep dive, plus
requested table rows. Preserve facts while omitting repeated IDs, generic disclaimers,
standalone limitations, endpoint transcripts and offers. Qualify uncertainty inline.
A how-to question does not request an environment audit or provisioning.

Keep commentary brief: relevant findings, meaningful delays, or blockers. Do not
narrate every reference read or API call. The final answer must stand on its own.
Show exact IDs when they disambiguate a resource or the user requests them.
Explain the product workflow directly. Helper names, CLI flags, skill-loading
mechanics and completion preambles are internal; omit them from ordinary answers.
HTTP methods, endpoint paths and request bodies belong in explicitly requested
API examples, not an ordinary how-to explanation.
Use the report's explicit totals; do not combine machines and instances into a
machine count. Cite the supplied public documentation URLs, not local skill files.

## Bound ordinary question work

Use the loaded skill's absolute path to resolve the plugin; do not search the
filesystem. Read the skill and only relevant references together in one tool call.
Use an explicit connection directly; consult safe connection summaries only when
selection or missing settings require it. Never dump raw credential configuration.

Prefer the skill's `nico_read.py inspect TOPIC` command. It collects and joins
relevant full inventories, including nested fields, and returns curated workflow
guidance with sources. The returned guidance is sufficient for ordinary how-to
answers; references are for requested exact APIs or details beyond it. Answer
from that report. Do not repeat the report through raw list/batch commands or
read reader source/help. One focused follow-up phase is justified only by an
identified fact the user requested that is absent, or an actual failure needing
diagnosis. A bounded sample alongside complete aggregates is not by itself a
reason to fetch all healthy resource details. Explicit audits and provisioning
follow their own evidence/readiness gates.

Reader stdout is sufficient evidence for ordinary questions. Do not create files
unless the user requests an artifact or a durable workflow requires a journal.
Use a writable destination for those cases. After a denied optional file write,
continue from stdout; do not retry file creation or recollect the same inventory.

## Complete requested live inspection

Every connected DSX question, including demo and conceptual questions, requires
fresh operational NICo reads through the bundled reader and use of returned state.
Choose relevant collections. For another DSX service, read the selected NICo Site
as deployment context and query that product's reader for its own resource state.
NICo context does not establish another service's health. Explicit generic/offline
requests can omit live reads; when no connection exists, say live state is unavailable.

For “show”, “list”, or “all” requests, cover the requested inventory and relationships,
including entries with no related resources. Check pagination, projection omissions,
and credential visibility before claiming completeness or absence. A failed or
partial read is not an empty inventory. A profile, metadata-only preflight, prior
answer, or command recipe does not establish current resource state.

If access fails, retain partial results and report the attempted read's concrete
limit once. Do not claim an unattempted read failed. Before answering, check that
the reader actually ran and the answer covers the returned evidence. No dashboard
links, frontend discovery, route verification, or JavaScript inspection are part
of DSX skill responses.

## Booth conversations

Reuse prepared access when presenting a demo or when `presentation.mode: booth`.
A question does not start connection repair, registration, installation, or tunnel
setup. Report an access failure and continue with available evidence; maintenance
requires a request. This overrides automatic recovery guidance in health skills.

Use the observation's actual target, visibility, and timestamp. Keep simulated or
virtual labels beside relevant sites/counts. `presentation.site_hardware` labels
are operator declarations; unlisted sites are unknown. A live API does not prove
physical hardware. Fresh-state follow-ups require fresh reads.

## Ground how-to guidance in the connected stack

Resolve the explicit/default/sole saved connection and use its known scope.
Ask only for an ambiguous target or an input needed for the task. Ground the
workflow in bounded relevant reads; avoid auditing the user's login or every
service. Read deployment metadata/schema only for version-sensitive claims,
requested exact commands, execution, or a relevant failure. An API version of
`dev` alone does not block a conceptual explanation.

State required identities and roles briefly. Saved credentials authenticate the
agent; they do not establish the user's shell login or another tenant's membership.
Do not add Kubernetes credential retrieval to an ordinary resource how-to.
Teaching a workflow does not authorize identity initialization, repair, or writes.

## Make qualifications specific and useful

State a material limit beside the affected claim once. Distinguish documented
capabilities, actual observations, planned writes, API acceptance, readiness, OS
boot, and application health. Historical status errors do not establish current
failure; compare current state and event times. Never invent successful writes,
integrations, health, or quota enforcement. Incomplete coverage cannot prove absence.
Preserve exact timestamps in evidence; show them when freshness affects the answer.

## Lead with the useful result

For authorized execution, state the chosen settings and practical effect, act,
then report the verified result and next step. Reuse existing authorization and
delegated choices. Preserve onboarding step numbers and readiness gates, including
reuse/skips. Report accepted/Pending separately from Ready and verified boot.
Keep durable nonsecret journals for resumable workflows. During long operations,
report meaningful state changes and the next check rather than narrating each poll.

## Show commands only when requested

Explain results and workflows in prose by default. A how-to, diagnosis, setup,
skill invocation, or execution request alone does not request command output.
When commands are explicitly requested, read [command examples](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico/references/command-examples.md)
and the relevant operation reference. Show complete raw REST/curl commands inline;
never require the user to run/source a helper script. Preserve authentication,
target, pagination, safety, and validation limits. Do not repeat writes to produce
examples. The demo's REST button asks for the original answer plus commands in
one response; complete requested live inspection as usual.

## Public documentation and operational handoffs

For ordinary answers, link public documentation inline before the final Live data.
Local skill/reference Markdown is internal guidance, not a user-facing source.
Requested artifact handoffs may link the actual evidence or journal file.
Deduplicate destinations and use descriptive labels. Use curated documentation in the relevant
reference; consult [sources](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico/references/api.md) when a source is missing or a version matters.
Do not invent URLs or fetch already supplied documentation only to verify a link.

For onboarding, include the current step's official guide/API links when introducing
or explaining it; later unchanged status updates need no repeated guide. Before
required questions, place relevant documentation in the preceding response's
Resources list and keep the card plain text. REST endpoints are connection metadata;
URLs inside requested commands stay with those commands.
