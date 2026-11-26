---
name: nico-onboarding
description: Guide and resume NICo infrastructure provisioning through the web UI’s ordered steps, from a registered site to an instance, with official documentation and verified progress. Use for infrastructure onboarding, not plugin connection setup.
---

<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Onboarding

## First action

Resolve `PLUGIN_ROOT` as the directory two levels above this `SKILL.md`; use
absolute paths derived from the installed skill, not the working directory.
The following commands are agent actions; show commands to the user only when requested.
Use the selected saved connection name for `NAME`. If none is selected, resolve the
saved default or sole connection; omit `--connection NAME` only for that resolution.

First read `references/steps.md` and resolve the saved run when resuming.
For a new guide, the first live read verifies Step 1's registered site:

```sh
python3 "$PLUGIN_ROOT/scripts/nico_read.py" --connection NAME list sites
```

Match the chosen site by ID, then continue at its first incomplete numbered step.
Do not create resources from this initial read; preserve the guide's authorization
and readiness gates. Load operation details for the current step only.

Turn Dante's Guided onboarding into a conversation and authorized execution.
Discover facts, collect resource choices, verify each result, and retain progress
for resumption. For plugin access alone, use [Connect](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico-connect/SKILL.md).
Connection setup never implies permission to provision infrastructure.

Read [clear responses and resource links](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico/references/response-presentation.md).
Explain the workflow and results without curl commands by default.
Show commands only when the user explicitly requests them, using REST API examples and the shared command guidance. Summarize supporting checks and keep
authentication prerequisites separate from the resource workflow.
For focused how-to questions, follow the shared connected-stack how-to rules:
ground the relevant steps in existing access and resources without starting an
onboarding run. When explaining the full guide, retain its original order. The
live workflow below applies to requests to run or resume onboarding.
Keep each step focused on chosen settings, intended action, observed state, and
the result. Put official documentation and evidence links in one final Resources
list; keep question cards free of duplicated links.

## Begin or resume the ordered guide

Read [the ordered steps and official documentation](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico-onboarding/references/steps.md).
A bare invocation starts at Step 1 and advances through the thirteen numbered
steps: provider foundation, provider-to-tenant handoff, then tenant workload.
Keep optional fabric between Steps 9 and 10. Do not substitute an outcome menu,
Site/Tenant/Both question, test-scenario choice, or a checklist-only response.

Preserve explicitly narrower scope, selected targets, and existing authorization.
For a saved run, use [execution and resumption](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico-onboarding/references/execution.md), revalidate
recorded IDs, and continue at the first unsatisfied gate using original numbering.
A full guide reaches Step 13 and requested boot verification unless the user limits
scope, cancels, or a concrete blocker remains. Intermediate milestones do not change
that endpoint. The sequence itself is not blanket authorization to create resources.

For repeatable booth runs, initialize the journal before the first mutation and
record reused prerequisites explicitly. Journal each Step 7 association before
writing so its unassociated baseline is captured. See the tracking contract in
[execution](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico-onboarding/references/execution.md). Reuse discovered hardware and Ready tenant
relationships for a repeatable baseline. The default
[Undo onboarding](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico-onboarding-undo/SKILL.md) lists allocated tenant Instances
and releases the selected one, preserving the foundation. After verified release,
start a new journal, visit all thirteen steps in order, record matching prerequisites
as reused, and launch a fresh Instance at Step 13. Do not resume an old completed
run to recreate its deleted Instance. Full foundation rollback requires an explicit
request and has discovery/invitation restoration limits. Never undo automatically
on failure.

## Resolve access and actual resources

Resolve [saved connections](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico/references/connections.md) and the selected site,
provider organization, and tenant organization. Provider and tenant may differ;
a UI perspective switch does not change authentication. Use the bundled REST reader
for discovery and the REST workflow helper for authorized writes. Follow
[REST access](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico/references/rest-access.md) and
[authentication](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico/references/authentication.md).

If access is missing, follow [access recovery](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico/references/access-recovery.md)
in this task and resume the guide. A credential with read-only access can support discovery,
but cannot execute creation. If write access is unavailable, prepare the current
action and identify the exact missing connection without claiming execution.

Verify deployment version and request contracts with deployment-matched
OpenAPI. Follow pagination and preserve partial/unavailable inventory as unknown.
Reuse resources only after checking exact identity, organization/site, readiness,
and dependencies. Site-wide counts and names alone do not establish completion.

Site registration and Site Agent deployment are prerequisites; do not POST another
Site or Machine. Machines emerge from Expected Machine discovery. Boot trust,
wildcard approvals, lockdown changes, and hardware reboots are separate operator
actions, never implicit onboarding fixes.

## Work one step at a time

Use [interactive choices](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico/references/interactive-prompts.md) when input is
needed, and [the conversation guide](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico-onboarding/references/conversation.md) for step-specific
questions and proposed defaults. The [operation reference](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico-onboarding/references/operations.md)
contains request shapes and readiness gates; read the current step's section rather
than loading every operation upfront.

For every step, including reuse and skips:

1. Introduce its original number and UI title with the selected settings, action,
   and observed state in a short update. Put its official guide/API references
   in Resources. Later result updates need not repeat unchanged documentation.
2. Discover eligible resources and collect only missing inputs for this step.
   If execution and choosing defaults are already authorized, explain the verified
   choice briefly and proceed without a card. For a required question, put relevant
   documentation links in the preceding response's Resources
   list; keep the tool question concise and self-contained in plain language.
3. Prepare the concrete action: target organization/site, resources, settings,
   and practical effect. Use a resource-specific execution card only when that
   action is not already authorized. Present the actual launch action at Step 13.
4. Execute within scope, save the accepted ID immediately, and verify
   the documented gate before dependent writes. An accepted request does not
   establish readiness.
   On success advance automatically; on failure retain the step and next check.

Use the conversation guide to translate CIDRs, allocation counts, and boot options
into understandable effects. Collect later settings when their step is reached.
Take credentials and boot content from protected sources; never print them in
cards, request arguments, logs, or journals. A plan-only or development test remains
within that scope. Read-only discovery does not authorize creation.

## Execute, verify, and preserve progress

Follow [execution and resumption](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico-onboarding/references/execution.md) for the workflow helper,
durable records, bounded polling, ambiguous writes, and target revalidation. NICo
validates operation schemas; the skill still owns selected settings, authorization,
the ordered sequence, and the readiness checks in the operation reference.

Check the actual VPC type before preparing address space. Explain skips for
unsupported/unneeded fabric, FLAT networking, or narrower scope. Advertised FNN
support is distinct from Core deployment configuration; investigate available
configuration before proposing FNN and retain resources if a prerequisite blocks it.

For tenant-capacity scope, verify type/machine associations, Registered compute
and network allocations, the derived Ready tenant block, and tenant site visibility.
An empty successful tenant instance list is acceptable; diagnose a site-association
403 with the [visibility guidance](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico/references/inventory-and-diagnostics.md#tenant-visibility-and-incomplete-onboarding).
For the full guide, verify the selected Instance and requested boot completion.
Ready alone proves neither OS boot, physical fabric programming, nor application health.

Finish with the shared [evidence view](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico/references/evidence.md#a-consistent-evidence-view):
what was created/reused, scope, observed readiness, remaining blockers, and the
next check. Keep exact IDs in the journal and the run-record link in Resources. Keep accepted
resources on failure; do not automatically undo partial setup or recreate
timed-out resources.

The [source and parity notes](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico-onboarding/references/source-and-parity.md) record the Dante
revision and deliberate adaptations. The installed skill needs no Dante checkout.
