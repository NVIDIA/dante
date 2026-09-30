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

Connected questions and follow-ups use the bundled readers for bounded REST evidence.
Other observational tasks can use matching adapter-backed native MCP tools; the bundled
MCP client and REST/CLI cover capability gaps and authorized writes. They never pass credential or REST endpoint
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

Small skill entrypoints route to task-specific facts. The agent reads only the
relevant operation or onboarding step. Booth answers explain the requested
workflow briefly and finish with documentation and verified nico-ui Resources.
Questions and follow-ups use bundled readers against the selected connection;
prepared-access failures remain coverage limits until maintenance is requested.

`scripts/read_output.py` provides optional compact REST output while saving full,
already-redacted evidence to a new private file. Projection preserves top-level
coverage, errors and request records; omissions are explicit. Follow-up snippets
use fresh reader request records, including pagination and failed requests.
Default output and native MCP behavior remain available to existing consumers.

Onboarding preserves selected scope, existing authorization, the thirteen steps,
exact-resource gates and durable progress. Missing choices use interactive input;
accepted requests, readiness and guest boot remain separate. UI links use actual
IDs and a verified UI base. Neither API credentials nor a UI shell proves browser
access. See the [reading guide](../skills/nico/references/reading.md),
[UI routes](../skills/nico/references/ui-links.md) and conditional
[presentation guidance](../skills/nico/references/response-presentation.md).

## Development and evaluation

`scripts/codex_desktop.py` launches the normal desktop or a named instance with
separate Codex and Electron state. Custom instances use a direct Responses API
provider and their own model catalog. The launcher writes no settings in the
normal Codex home and runs no inference service. See [desktop launch](codex-desktop.md).

`scripts/plugin_dev.py` prepares and validates the bundle through installed creator
helpers, then reinstalls and compares the installed file set. Desktop discovery
requires a separate live refresh and picker check. See [development](development.md).

Utility unit tests exercise deterministic behavior. The
[behavioral scenarios](evaluations.md) supply synthetic task inputs and independent
trace checks; they do not prove that an agent chose those actions or a UI rendered.
Actual agent evaluations, desktop checks, and authorized live demo rehearsals
provide separate layers of evidence. See [the demo guide](demo.md).
