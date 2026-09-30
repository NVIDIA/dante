---
name: nico-health
description: Explain NICo environment or site health from observed API access, inventory, and resource dependencies. Use for health summaries, before/after checks, and readiness reviews; preserve evidence and coverage while keeping infrastructure inspection read-only.
---

<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Health

For every connected question, **run `scripts/nico_read.py` against the selected
operational deployment in this turn and include verified nico-ui links**. Use
the shared [live inspection contract](../nico/references/response-presentation.md#complete-requested-live-inspection)
for the requested inventory, coverage, and unavailable access.

Inspect the selected NICo environment and report its observed health. Use existing
clients and credentials where available. When access needs setup, follow the
[shared access recovery workflow](../nico/references/access-recovery.md) in this
task, then resume the check. Local client setup is part of reaching the requested
environment; infrastructure inspection remains read-only. Do not repair
infrastructure, launch hardware validation, or create resources during a healthcheck.

Read [clear responses and resource links](../nico/references/response-presentation.md).
In booth mode, use prepared access and report its limits; run connection recovery
only when requested. Apply that exception before the recovery steps below.
Explain the workflow and results without CLI or curl commands by default.
Show commands only when the user explicitly requests them, using only the requested
interface(s) and the shared command guidance. Summarize supporting checks and keep
authentication prerequisites separate from the resource workflow.
For instructional-only questions, follow the shared connected-stack how-to rules:
resolve existing access and ground the guidance in that stack using relevant bounded
reads. A full healthcheck or access setup requires the corresponding task scope.
Lead with findings and coverage; put documentation, nico-ui, and evidence links in
one final Resources list. Use the shared
[object-link contract](../nico/references/ui-links.md) for concrete Sites/resources,
retaining exact IDs in evidence and object URLs and observed state in the summary.

## Resolve scope and access

Load [plugin connections](../nico/references/connections.md) first. List connections,
select the explicit/default/sole connection, and resolve its available interfaces. If none
exists, execute [plugin onboarding](../nico-connect/SKILL.md) to save access and
resume this healthcheck. Reuse its read-only scope; don't ask about provisioning.
When this healthcheck is already called by onboarding, use its selected record
without recursing. A fresh conversation should not need the endpoint or credentials
repeated. Verify REST and configured MCP access separately.

Reuse the user's endpoint, organization, site, and connection profile. Read the
[CLI/auth guide](../nico/references/cli-and-auth.md) to resolve effective settings
without exposing credentials. Use the bundled readers for connected questions;
otherwise follow [interface selection](../nico/references/interfaces-and-mcp.md).
Use the bundled MCP client when native tools are unavailable, and REST/CLI for
capability gaps. Check installed CLI help or deployment-matched API documentation
before choosing commands, filters, and fields.

Use [interactive prompt cards](../nico/references/interactive-prompts.md) for any
missing target choices; never ask questions inline. Do not select the first site when several
are available. If the user requests an environment-wide check, inspect all sites
visible in the selected organization and state that visibility boundary. Tenant
inventory cannot establish the health of an entire provider fleet.

Record the observation time, effective endpoint, organization, selected site IDs,
client/API version where available, and provider/tenant visibility. Start with a
bounded authenticated read of documented metadata or inventory. Avoid provider or
tenant retrieval operations that can initialize entities. A local client version
or successful unauthenticated endpoint alone does not establish authenticated access.

Classify connection failures as local client, network/TLS, authentication, or
authorization failures based on evidence. Do not infer an unhealthy site from an
inaccessible API. Avoid unchanged retries beyond two attempts. If access is missing or unusable,
execute the shared access recovery workflow before concluding the check. Do not
end with an inconclusive report and a suggestion to invoke another skill when
guided setup can make progress. Never dump configuration, tokens, private
keys, debug HTTP exchanges, or secret-bearing error bodies.

## Collect health evidence

Use [the observation helper and evidence view](../nico/references/evidence.md)
for a repeatable site snapshot, instance diagnosis, or before/after comparison.
This helper still collects through REST. It supplies an initial evidence set;
follow relevant anomalies rather than claiming its fixed collection establishes
complete fleet health. For a narrowly
scoped question, a direct read may be enough.

Read [inventory and diagnostics](../nico/references/inventory-and-diagnostics.md)
for resource semantics and diagnostic leads. Use supported site filters and follow
pagination. If a collection fails partway, retain the collected evidence and mark
its counts and coverage as partial. Fetch details selectively for anomalies rather
than reading every object's history and logs by default.

| Area | Evidence and interpretation |
| --- | --- |
| API access | Authenticated read result against the intended endpoint and organization; distinguish reachability from permission to inspect each resource class. |
| Sites | Returned status, reported errors, and available timestamps for each selected site. Interpret states using the matching deployment documentation. |
| Machines | Counts by observed state, reported health issues, and anomalous machine IDs. Inspect available health reports, metadata, and status history for affected machines. Separate maintenance, ingestion, and allocated machines from unexplained failures. |
| Instances | Counts by observed state and affected instance IDs; use status history and timestamps to distinguish an ongoing transition from a documented failure. Follow returned machine, site, and network dependency references for anomalies where permitted. |
| Onboarding readiness | When requested or when inventory/errors reveal missing setup, compare the chosen onboarding endpoint with its dependency gates in the [onboarding operation reference](../nico-onboarding/references/operations.md). Report missing or pending dependencies without executing setup. |

When an inventory request returns 403, inspect its sanitized API reason before
calling it a credential or role problem. In particular, a tenant/site association
error can indicate incomplete capacity onboarding. Follow the
[tenant visibility diagnostic](../nico/references/inventory-and-diagnostics.md#tenant-visibility-and-incomplete-onboarding)
to distinguish that case from denied access. Do not stop at the HTTP status.

Distinguish connection onboarding from resource readiness. A registered site and
Ready tenant account can be accessible with no allocated capacity or instances.
Report that state without calling plugin onboarding incomplete. If the user's
intended workload requires missing resources, name the first unsatisfied dependency
and link to [resource provisioning](../nico-onboarding/SKILL.md), carrying the
verified IDs and remaining choices. Don't suggest provisioning merely to make an
inventory check pass, and don't imply a previous setup failed without its requested
outcome and evidence. A healthcheck does not authorize allocating or launching.

Do not invent a universal timeout for a stuck resource. Use a documented threshold,
the user's expected completion time, or observed history; otherwise describe the
current state and duration without asserting it is stuck. Missing or old health
evidence is a coverage limitation, not proof that a resource is healthy. Empty
inventory is not a failure by itself, nor proof of expected capacity: compare with
the user's stated expectations when available.

REST readiness does not prove OS boot, workload health, physical fabric programming,
or complete hardware health. Include those checks only when requested and supported
by available evidence. Use native MCP when it exposes the required evidence, or
supported REST reads/`nicocli` commands for deeper site diagnostics. Report missing
diagnostic coverage when the supported interfaces do not expose the required evidence.
Read existing validation results; do not launch validation jobs, reboot, reset,
re-explore, change trust, or rotate credentials during the check.

## Report findings and coverage

Lead with one of these conclusions and qualify it by scope:

- **Healthy within checked scope:** applicable checks completed and showed no
  observed issues. State what was outside the check.
- **Issues found:** observed failures or degraded resources, with any incomplete
  coverage called out separately.
- **Inconclusive:** insufficient access, incomplete collections, or missing evidence
  prevents a health conclusion and no confirmed issue was observed.

Use the shared [evidence view](../nico/references/evidence.md#a-consistent-evidence-view),
including failed, skipped, stale, or partial checks. Never count those as passes.
Successful access alone is an access check, not an overall health pass.

Label the effective endpoint as REST API connection metadata. Follow the shared
[browser-link guidance](../nico/references/connections.md#present-connection-targets-and-browser-links)
when presenting service endpoints. Include nico-ui object links in Resources;
a local snapshot can additionally preserve the health report's observation time
and coverage. API access alone does not establish a browser session.

For each actionable finding, propose the narrowest next diagnostic or remediation.
Continue useful read-only diagnosis within scope, but treat remediation as separate
work unless the user already authorized it. Return a snapshot; create a recurring
monitor only when the user requests one.
