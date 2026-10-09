<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Architecture

The plugin makes Codex an operational interface to NICo through focused skills
and small Python utilities. Skills own task interpretation, choices, domain
reasoning, and authorization. Utilities make connection handling, evidence
collection, and workflow records repeatable. They do not replace NICo's API or
server-side authorization.

The `rms`, `launchlayer`, and `vmaas` skills extend documentation-based question
answering to other DSX services. Each contains a public source table and dated
API coverage notes. RMS links its documented API contracts for reference only. LaunchLayer and VMaaS
add service-specific OpenAPI 3.1 snapshots with provenance, separate API guides,
and verified schema-serving observations alongside public integration/architecture
references. Large YAML contracts load only for the relevant service. The shared
compute-provisioning schema is stored once under LaunchLayer and linked from VMaaS;
VM images have their own source snapshot. Live-served contracts take precedence
over unverified source copies, and historical endpoints are not connection defaults.
`launchlayer_read.py` and `vmaas_read.py` add bounded live REST reads using
independent service profiles in the existing registry. Their shared
`dsx_service_read.py` implements service routing, query validation, and coverage;
HTTP credential/redaction primitives are shared with NICo. Service-only profiles
need no NICo endpoint. See [service read access](service-read-access.md). RMS
remains documentation-based, with no live service reader.

All service queries and authorized writes use REST API calls. Operations without
verified REST endpoints remain explicit coverage limits or blockers. The service
readers share transport, authentication, and redaction primitives; observation and
workflow helpers compose those readers.

## Demo catalog and entry point

`dsx-demo` owns a packaged question catalog and an inline picker template.
`scripts/dsx_demo.py` validates the catalog, builds scoped requests, and renders
local HTML without service access. It reads only saved connection names/default
into the picker; credential sources and profiles never enter the HTML. Each choice
has prebuilt scoped requests, so local switching updates questions, curl follow-ups,
and onboarding together without mutating the registry or carrying another
connection's site filter. The Codex host supplies rendering and the
follow-up message bridge. Missing host support falls back to a selectable prompt
or numbered list; the picker needs no separate web server.
The helper emits Codex's ASCII `::codex-inline-vis{path="..."}` directive for the
final response, avoiding private-use Unicode delimiters that some models omit.
The onboarding actions route to the existing skill without duplicating its steps.
Question requests add the relevant product skill names and installed `SKILL.md`
paths before the unchanged catalog wording. The model must read those files before
choosing service tools. This supports loading after a visualization handoff without
claiming that text mentions trigger native skill injection. REST requests append
the command request to the original question, retaining its product routing and
scope without requiring a preceding answer.
Prepared questions also name their focused inspection topic. Once a connection
is selected, the shared request builder supplies the exact scoped report command,
so the model need not choose between ingestion inventory and machine history.
Implicit skill-discovery evaluations retain their normal discovery behavior.

`evals/benchmark.py` consumes the catalog from the selected plugin and uses the
same request builder for installed-plugin evaluations. Source-snapshot mode remains
available for controlled comparisons. All reports and live settings stay outside
the plugin. Evaluation rubrics are developer material, not model answer context.

## Connection and observation

`scripts/nico_connections.py` manages a user-owned registry without calling NICo.
Skills resolve an explicit connection, saved default, or sole connection before
asking for target details. Registry and credential sources live outside the
repository and installed cache. The same connection survives tasks and updates;
bearer tokens are acquired when needed and never stored in the registry.

`scripts/nico_read.py` makes bounded observational REST calls,
excluding initialization and validation actions and redacting secret fields.
Its client-side filter does not turn an administrative credential into a read-only
server role.
The response field `isCloudInit` remains visible only when its value is a JSON
boolean, so workflow expectations can distinguish true and false OS metadata.
Boot content, malformed values under that name, and other sensitive fields remain
redacted. The field does not establish valid cloud-config or completed OS boot.

User-facing instructions explain workflows, results, and next steps in concise bullets.
All skills show curl or shell commands only when the user specifically asks
for commands; ordinary how-to, setup, diagnosis, and execution requests do not
imply that request. Internal command execution remains available for authorized
work. When requested, show only the requested interface or interfaces, with
explicit authentication prerequisites. Requested authentication commands use the
complete raw procedure from the relevant reference without an external Bash
helper. Credential stores remain outside the plugin and tokens stay private.
Verification distinguishes source-checked syntax, live reads, and executed writes.

Connection setup discovers an existing REST service and verifies its deployment,
organization/API segment, reachable address, renewable authentication, and inventory.
Authorized local setup can maintain a loopback tunnel to that service. The connection
manager persists nonsecret target and credential-source references outside the
plugin cache. Service queries use the saved REST endpoint without per-call routing
or credential overrides.

`scripts/nico_observe.py` builds scoped snapshots, dependency-oriented instance
diagnoses, before/after comparisons, and demo preflight reports from the read client.
Its collection backend and the workflow helper’s execution and read-back paths
share REST access.
Artifacts carry source, time, target, evidence, findings, and coverage. Incomplete
inventory cannot prove absence, and fixture rehearsals cannot establish live health.
The agent explains these results and collects further evidence for the actual task.

## Guided provisioning and durable progress

`nico-onboarding` follows only Dante's Guided onboarding: thirteen numbered steps,
with optional fabric between Steps 9 and 10, official documentation at every step,
and exact-resource reuse. Explicit narrower scope is retained. Connection setup
and read-only inspection do not provision infrastructure.

`scripts/nico_workflow.py` maintains a nonsecret run journal around concrete actions.
Planning records selected intent and protected request references. Authorized
execution records accepted IDs; checks and resumption revalidate the connection
target, exact resource identity, requested fields, and configured evidence gate
without blindly retrying an ambiguous write. Run scope is descriptive metadata,
not an execution authorization or scheduler. Skills retain
the ordered sequence, schema selection, prerequisites, and user authorization.
An accepted request is distinct from resource readiness, OS boot, and application
health. Missing deployment prerequisites retain accepted resources for resumption.
Persistent relationships such as machine-to-type associations have stable field
gates; availability for a new launch is checked separately because a successful
launch can naturally make the selected Machine InUse.

`nico-onboarding-undo` defaults to `scripts/nico_instance_release.py`: live tenant
instance inventory, an explicit selection, a separate release record, and one
Instance DELETE. It requires no creation provenance or onboarding journal, pins
both tenant and provider contexts, refuses changed placement, and verifies Machine
release while preserving the foundation. The next onboarding pass uses a new
journal and reuses prerequisites in order. Pending/uncertain attempts only check.

For explicitly requested full saved-run rollback, `scripts/nico_undo.py` reverses
proven run-owned changes.
Forward records distinguish reused, derived, and unknown resources; single-machine
association writes capture an explicit null type before submission. Undo previews
and checks are observational; each authorized apply sends one DELETE, journals its
attempt before I/O, and blocks prerequisites until disappearance or restoration is
verified. Skills review external dependents and deployment contracts; NICo retains
server-side reference protection. Unknown ownership and irreversible baseline
changes block reset. A started rollback disables forward writes on that journal.

## Interaction and evidence

The shared DSX [presentation contract](../skills/nico/references/response-presentation.md)
keeps each response focused on selected settings, intended action, observed state,
and result. It distinguishes workflow explanations from health and investigation reports.
How-to answers teach the requested operation and use relevant bounded live reads
for examples. Tables are optional comparisons. Exact observation metadata stays
in evidence unless the question needs it; material blockers stay in the answer.
REST result metadata carry observation time, target,
credential-visible scope, and validated nonsecret presentation settings. Saved
hardware labels are operator declarations, not attestations. Collection completeness
describes pagination only. REST failures retain safe HTTP status categories while
withholding raw error bodies and credentials.
In booth mode, combined questions lead with workflow bullets and inline public
documentation links, then end with minimal live data. Local skill/reference files
are internal guidance. Material uncertainty qualifies the relevant fact; there is
no separate limitations section or inventory recap.
Read failures do not trigger connection repair or client setup during the answer.
Guided operational questions retain their relevant official documentation in the
preceding response's Resources list; requested artifacts may link actual files.
The agent summarizes
operations and supporting reads without an unsolicited command transcript.
An explicit request for service commands receives REST examples using curl. Requested commands preserve target,
inputs, pagination, and identity scope, and identify what actually ran.
How-to answers resolve the saved connection and use current evidence or bounded
reads for relevant facts. Authentication prerequisites are distinct from the
workflow: the connection's Kubernetes credential source does not require the user
to run kubectl for a resource how-to. Explicit requests for login/setup commands
retain the full raw authentication procedure and its verification requirement.

Applicable official guide/API documentation accompanies conditional, unexecuted
examples. Generic examples apply when no connection exists or generic/offline
guidance is requested. A known access failure stays explicit and comes before
dependent steps; repair needs corresponding authorization. Missing tenant
credentials remain a stated prerequisite rather than displacing the workflow with
provider diagnostics. Complete existing-account inventory is still required before
asserting an invitation is absent or submitting a new one.
Mixed-system explanations identify ownership and verified interfaces for each
step without treating other products' operations as NICo capabilities. Detailed
read evidence and repeated identifiers remain available in linked artifacts
rather than repeated narration. Skills can reduce avoidable tool churn; they
cannot hide Codex's built-in tool activity.

Existing authorization and verified defaults permit automatic progress within the
selected scope. An actual missing choice or required authorization uses an eligible
input-tool card. The immediately preceding assistant response carries the question's
official documentation links in its Resources footer; the tool
question is concise plain text without duplicated links. The interaction contract
preserves answers and keeps required asynchronous input active. If input is
unavailable, dependent work pauses without inventing a choice. Build-specific card
rendering and recovery belong to a separate desktop reference; tool acceptance,
visual verification, answer delivery, and live execution remain distinct claims.

Findings use a consistent evidence view: scope/time, observed state and coverage,
explanation with IDs, and the next useful action. Reports are local snapshots;
API credentials do not authenticate a browser UI. Before/after observations do not
by themselves prove causation.

Ordinary questions use one focused `nico_read.py inspect TOPIC` invocation. Its
`dsx_inspect.py` collector reuses reader authentication and caches reads only within
that invocation. It joins tenant/resource identities, computes counts and health
across all collected pages, classifies allocations by constraints, and correlates
Expected Machines by site plus machine ID or unique serial. Diagnostics select one
resource; a complete inventory without current failures ends the failure inspection.
Missing health, timestamps, source coverage and display omissions remain explicit.
VM/quotas topics compose the existing service readers with their saved scopes;
the helper introduces no endpoints, writes, or connection overrides. Curated
topic explanations live in `inspection-guides.json`; API/execution details remain
in references. At most one focused follow-up phase fills missing requested facts.
`nico_read.py batch` remains available for raw related collections. Reader stdout
is sufficient evidence; artifact creation is reserved for requested reports and
durable workflows. Skills do not generate dashboard links or inspect frontend routes.

## Development and evaluation

`scripts/codex_desktop.py` launches the normal desktop or a named instance with
separate Codex and Electron state. Custom instances use a direct Responses API
provider and their own model catalog. The launcher writes no settings in the
normal Codex home and runs no inference service. Its optional `--dsx-connection`
binding validates and copies one saved profile into an instance-local registry,
persists the default and shell environment, and backs up changed settings. The
binding is independent of the inference provider; setup does not acquire credentials,
call services, or manage tunnels. See [desktop launch](codex-desktop.md).

`scripts/plugin_dev.py` prepares and validates the bundle through installed creator
helpers, then reinstalls and compares the installed file set. Desktop discovery
requires a separate live refresh and picker check. See [development](development.md).

Utility unit tests exercise deterministic behavior. The
[behavioral scenarios](evaluations.md) supply synthetic task inputs and independent
trace checks; they do not prove that an agent chose those actions or a UI rendered.
Actual agent evaluations, desktop checks, and authorized live demo rehearsals
provide separate layers of evidence. See [the demo guide](demo.md).
