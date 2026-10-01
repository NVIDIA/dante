---
name: nico
description: Inspect NVIDIA Infra Controller (NICo), explain instance and machine readiness, compare observed state, and carry out authorized infrastructure workflows. Use for NICo questions, diagnostics, capacity planning, and provisioning; specialized skills handle connection setup and the guided onboarding sequence.
---

<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# NICo

## First action

Resolve `PLUGIN_ROOT` as the directory two levels above this `SKILL.md`; use
absolute paths derived from the installed skill, not the working directory.
The following commands are agent actions; show commands to the user only when requested.
Use the selected saved connection name for `NAME`. If none is selected, resolve the
saved default or sole connection; omit `--connection NAME` only for that resolution.

For “list tenants”, the first service command is:

```sh
python3 "$PLUGIN_ROOT/scripts/nico_read.py" --connection NAME list tenants
```

For site inventory use `list sites`; for machines use `list machines --site SITE_UUID`
after resolving the requested site's UUID. Named lists paginate automatically and
return compact rows, status counts and explicit coverage. For omitted details use
`rest PATH --summary` with a documented path. Add `--output /absolute/new/evidence.json`
to retain full sanitized results. Read [tenant setup](references/tenant-setup.md)
for tenant workflow claims. Read other references only for the current task.

For every connected question, **run `scripts/nico_read.py` against the selected
operational deployment in this turn, use its returned resource state, and include
a verified nico-ui link in the answer**. This includes how-to, conceptual, and all
demo questions. Follow the shared [live inspection contract](references/response-presentation.md#complete-requested-live-inspection)
for scope, pagination, and unavailable access. Documentation alone is incomplete.

Use NICo's supported interfaces to answer the user's infrastructure question or carry out
their authorized workflow. This plugin supplies guidance; it does not supply
credentials or a NICo deployment. It includes a connection manager and a bounded
REST read client. All service queries and authorized writes use REST API endpoints.

Read [clear responses and resource links](references/response-presentation.md).
Teach the requested workflow directly. Use relevant live examples and tables only
when they help explain or compare; keep detailed investigation in the evidence.
Explain the workflow and results without curl commands by default.
Show commands only when the user explicitly requests them, using REST API examples and the shared command guidance. Summarize supporting checks and keep
authentication prerequisites separate from the resource workflow.
Lead with the useful finding or action and put documentation, nico-ui, and evidence
links in one final Resources list. Keep exact IDs in evidence and object URLs;
show them in prose when needed. Use the shared
[object-link contract and route table](references/ui-links.md) for verified routes.

## Choose the relevant workflow

When a question combines an explanation with “then show me”, “list”, “current”,
or another request to inspect the deployment, complete both parts. The inspection
requires actual reads of the selected connection in this turn and returned state
in the answer; instructions for the user to run those reads are not completion.
Follow the shared [live inspection contract](references/response-presentation.md#complete-requested-live-inspection),
including bundled readers for every connected question and verified nico-ui links.

For “how do I” and conceptual questions, explain the workflow and ground it in
bounded live reads from the existing connection. Follow [grounded how-to guidance](references/response-presentation.md#ground-how-to-guidance-in-the-connected-stack)
to verify the relevant facts and explain the workflow for that stack.
State the user's authentication prerequisites separately from the workflow;
agent-side verification need not appear as user commands. Do not present known
access failures or missing identities as satisfied prerequisites. For tenant
questions, read [tenant setup](references/tenant-setup.md) before explaining the workflow.
Use generic examples when no connection exists or the user explicitly requests
generic/offline guidance. Teaching a workflow does not authorize provisioning or
start a setup flow. Identify steps owned by other systems. State a missing interface or source only
when it limits the requested answer. Use [RMS](../rms/SKILL.md) for rack management,
[LaunchLayer](../launchlayer/SKILL.md) for its service APIs and integrations, and
[VMaaS](../vmaas/SKILL.md) for VM service questions. Their source tables state
API coverage; check the selected connection's optional `services` map for their
independent endpoints. A NICo endpoint alone does not establish service access.

For initial plugin setup or adding/managing saved deployment connections, use
[connection setup](../nico-connect/SKILL.md). A request such as “add a connection
to my lab” belongs there.
For explicitly requested site, tenant, or instance creation, use
[resource provisioning](../nico-onboarding/SKILL.md).
For selecting an allocated tenant instance to release for another demo, or an
explicit full rollback of a saved onboarding run, use
[Undo onboarding](../nico-onboarding-undo/SKILL.md).
The default connection workflow is read-only.

Load only the references needed for the task:

| Task | Reference |
| --- | --- |
| Add, select, update, or forget a saved plugin connection | [Connection setup skill](../nico-connect/SKILL.md) |
| Check environment or site health and summarize findings and coverage | [Healthcheck skill](../nico-health/SKILL.md) |
| Capture infrastructure state, diagnose an instance, or explain before/after changes | [Evidence and observation helpers](references/evidence.md) |
| Resolve REST connection and authentication details | [Authentication](references/authentication.md) |
| Explain tenant creation, identity-provider prerequisites, invitations, or acceptance | [Tenant setup](references/tenant-setup.md) |
| Inspect inventory, unhealthy machines, or an instance that is not ready | [Inventory and diagnostics](references/inventory-and-diagnostics.md) |
| Plan or execute allocations, networking, and instance provisioning | [Provisioning](references/provisioning.md) |
| Register hardware, verify ingestion, or manage site trust | [Host ingestion](references/host-ingestion.md) |
| Use REST reads and authorized writes | [REST access](references/rest-access.md) |
| Find authoritative docs or resolve a version discrepancy | [Sources and versions](references/api.md) |

These references were curated from upstream GitHub documentation and public docs
on 2026-09-16. They support operational work; they are not an exhaustive API catalog.

## Interactive user input

When input is needed, follow [interactive choices](references/interactive-prompts.md).
Read-only queries with a resolved target need no artificial questions. Reuse the
user's choices and authorization; dependent work waits for missing required answers.

## Establish context

For live tasks and connected how-to examples, read [plugin connections](references/connections.md)
and resolve the explicit/default/sole connection before discovery. Apply the
following checks to live work and the facts needed for connected how-to answers;
an explicit generic/offline request can skip live discovery. Saved state is shared
across conversations, outside the plugin cache.

- Execute the bundled REST readers for live service queries, following
  [REST access](references/rest-access.md) and the live inspection contract.
- Use the REST observation/workflow helpers when their evidence or durable
  execution contract is needed. Preserve the selected target and credential scope.
- Resolve the API endpoint, organization, site, and provider/tenant/service-account
  context from existing configuration. Ask only for missing details needed for the
  task. Have credentials configured outside the conversation; do not print tokens.
- Check the deployed API version using its documented metadata endpoint before
  relying on version-sensitive operations. Follow the documentation matching that
  deployment. Do not invent URL paths, filters, or response fields.
- Read [the source guide](references/api.md) when locating authoritative documentation
  or resolving a discrepancy. Retrieve the relevant endpoint documentation as
  needed, rather than loading the entire API catalog.
- Keep tokens, configuration secrets, and credential request bodies out of logs.

## Investigate and act

- For an investigation, collect resource IDs, current states, health reports, and
  status history as relevant. Follow endpoint pagination before describing a list
  as complete. Separate observations from explanations that still need evidence.
- NICo's initial provider/tenant retrieval calls can initialize entities. Do not
  assume every GET is free of side effects; check documented semantics during setup.
- For provisioning, resolve dependencies and check readiness before submitting
  dependent operations. An accepted request is not evidence of completion.
- Match writes to the user's authorized scope. A request to investigate or plan
  is not authorization to change infrastructure. Respect existing authorization;
  do not repeatedly ask for permission already given.
- After a write, retrieve its status and report the actual result. Bound polling
  and report pending state when it has not completed. Before retrying an ambiguous
  create response, check whether the resource already exists.
- Retain exact organization/site/resource IDs in evidence and verified object
  links; show IDs in prose when they help identify or disambiguate a finding.
  For live execution tasks with unavailable access, follow
  [access recovery](references/access-recovery.md): repair the selected connection
  in this task and resume the requested operation once verified.
  Do not substitute a plan or ask the user to invoke another skill for a live task.
  Never present examples as live infrastructure data.

For requested investigations and health reports, use the compact view in [evidence](references/evidence.md):
answer, scope/time, relevant state and coverage, explanation, and next action.
For provisioning or resumption, link the durable run record and distinguish
accepted requests, verified resource readiness, and OS boot confirmation.
