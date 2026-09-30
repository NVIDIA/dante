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
API coverage notes. RMS links its gRPC protobuf contracts. LaunchLayer and VMaaS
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
remains documentation-based; no new native MCP server is introduced.

`nico-cli` (`nicocli`) is the only NICo CLI the plugin installs or uses. Operations
unavailable through supported REST/CLI/MCP interfaces remain explicit coverage
limits or blockers.

## Demo catalog and entry point

`dsx-demo` owns a packaged question catalog and an inline picker template.
`scripts/dsx_demo.py` validates the catalog, builds scoped requests, and renders
local HTML without service access. It reads only saved connection names/default
into the picker; credential sources and profiles never enter the HTML. Each choice
has prebuilt scoped requests, so local switching updates questions, curl follow-ups,
and onboarding together without mutating the registry or carrying another
connection's site filter. The Codex host supplies rendering and the
follow-up message bridge. Missing host support falls back to a selectable prompt
or numbered list; there is no separate web server or new native MCP dependency.
The onboarding actions route to the existing skill without duplicating its steps.
Question requests add only the relevant explicit product skill names before the
unchanged catalog wording, so installed discovery is reliable without turning the
simulated user question into a presentation specification. REST follow-ups retain
the original question's product routing.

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

`scripts/nico_read.py` makes bounded observational REST or upstream MCP calls,
excluding initialization and validation actions and redacting secret fields.
Its client-side filter does not turn an administrative credential into a read-only
server role.
The response field `isCloudInit` remains visible only when its value is a JSON
boolean, so workflow expectations can distinguish true and false OS metadata.
Boot content, malformed values under that name, and other sensitive fields remain
redacted. The field does not establish valid cloud-config or completed OS boot.

User-facing instructions explain workflows, results, and next steps in prose.
All skills show CLI, curl, or shell commands only when the user specifically asks
for commands; ordinary how-to, setup, diagnosis, and execution requests do not
imply that request. Internal command execution remains available for authorized
work. When requested, show only the requested interface or interfaces, with
explicit authentication prerequisites. Requested authentication commands use the
complete raw procedure from the relevant reference without an external Bash
helper. Credential stores remain outside the plugin and tokens stay private.
Verification distinguishes source-checked syntax, live reads, and executed writes.

Connection setup discovers the deployed Kubernetes `nico-mcp` workload, Service,
Ingress, and ready endpoints before considering a local process. It verifies the
server's REST target, organization/API segment, reachable address, authentication,
catalog, and an observational inventory result. Authorized local setup can maintain
a loopback tunnel to an existing service; it does not mutate the cluster or create
a duplicate server to work around unavailable access.

`scripts/nico_codex_mcp.py` verifies that saved endpoint and registers a native Codex
stdio connection through `scripts/nico_mcp_adapter.py`. The adapter forwards the
upstream server's discovered observational tools through the existing read client;
it has no NICo resource implementation or listening network service. Each operation
reloads and checks the saved target, acquires fresh credentials, pins organization
and API routing, and redacts results before delivering them to Codex. Collection
results expose pagination and coverage in model-visible text. This avoids relying
on HTTP authentication challenges from upstream: the deployed server can report a
backend 401 inside an HTTP 200 tool error, which does not trigger Codex's header
helper refresh. Credentials stay in memory and authenticated upstream transport.
A content-addressed runtime outside the plugin cache survives plugin upgrades;
re-running registration installs current code and replaces only an unchanged,
plugin-owned entry. Registration preserves unrelated settings and enables only
the catalog's supported observational tools.
The helper handles registration, while the connection skill owns Kubernetes
discovery and target verification. Saved records, Codex configuration, and actual
task tool availability remain distinct evidence.

Skills prefer matching adapter-backed native MCP tools for supported observational
reads. They fall back to the bundled MCP client when task tools are absent, then REST/CLI for
capability gaps and authorized writes. They never pass credential or REST endpoint
overrides to native tools; any organization/API arguments must match the selected
connection. Older direct HTTP registrations must be upgraded before use; until
then, the bundled read client provides the same pinned routing and redaction.

`scripts/nico_observe.py` builds scoped snapshots, dependency-oriented instance
diagnoses, before/after comparisons, and demo preflight reports from the read client.
Its deterministic collection backend remains REST, as do the workflow helper's
execution and read-back paths; native registration does not replace those helpers.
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

## Interaction and evidence

The shared DSX [presentation contract](../skills/nico/references/response-presentation.md)
keeps each response focused on selected settings, intended action, observed state,
and result. It distinguishes workflow explanations from health and investigation reports.
How-to answers teach the requested operation and use relevant bounded live reads
for examples. Tables are optional comparisons. Exact observation metadata stays
in evidence unless the question needs it; material blockers stay in the answer.
REST envelopes and native MCP result metadata carry observation time, target,
credential-visible scope, and validated nonsecret presentation settings. Saved
hardware labels are operator declarations, not attestations. Collection completeness
describes pagination only. MCP failures retain safe HTTP status categories while
withholding raw error bodies and credentials.
In booth mode, combined questions lead with the live finding and a short explanation.
Read failures do not trigger connection repair or client setup during the answer.
All generated documentation, nico-ui, and evidence links belong in a
deduplicated Resources list at the bottom of that response. The agent summarizes
operations and supporting reads without an unsolicited command transcript.
An explicit request for CLI or curl commands receives the requested form; asking
for both receives separate labeled sections. Requested commands preserve target,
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
official documentation and actual-object links in its Resources footer; the tool
question is concise plain text without duplicated links. The interaction contract
preserves answers and keeps required asynchronous input active. If input is
unavailable, dependent work pauses without inventing a choice. Build-specific card
rendering and recovery belong to a separate desktop reference; tool acceptance,
visual verification, answer delivery, and live execution remain distinct claims.

Findings use a consistent evidence view: scope/time, observed state and coverage,
explanation with IDs, and the next useful action. Reports are local snapshots;
API credentials do not authenticate a browser UI. Before/after observations do not
by themselves prove causation.

The shared [nico-ui link contract](../skills/nico/references/ui-links.md) gives all
skills a common route table for live resource links. Skills combine the selected
UI base with verified object/Site IDs and encode each component; they preserve
official documentation and local evidence links in the same Resources footer.
Onboarding carries these references through choices, accepted results, reuse, and
resumption. Objects without detail routes use labeled page or related-object links. UI navigation
does not establish readiness or change the selected API target or authorization.

## Development and evaluation

`scripts/codex_desktop.py` launches the normal desktop or a named instance with
separate Codex and Electron state. Custom instances use a direct Responses API
provider and their own model catalog. The launcher writes no settings in the
normal Codex home and runs no inference service. See [desktop launch](codex-desktop.md).
Its `qwen` subcommand is the fixed-backend preset for the NVIDIA-hosted Qwen model.

`scripts/plugin_dev.py` prepares and validates the bundle through installed creator
helpers, then reinstalls and compares the installed file set. Desktop discovery
requires a separate live refresh and picker check. See [development](development.md).

Utility unit tests exercise deterministic behavior. The
[behavioral scenarios](evaluations.md) supply synthetic task inputs and independent
trace checks; they do not prove that an agent chose those actions or a UI rendered.
Actual agent evaluations, desktop checks, and authorized live demo rehearsals
provide separate layers of evidence. See [the demo guide](demo.md).
