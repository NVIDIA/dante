<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# DSX Codex plugin

Use Codex to inspect NVIDIA Infra Controller (NICo), explain readiness failures,
guide authorized infrastructure provisioning, and answer questions about NVIDIA
RMS, LaunchLayer, and VMaaS with public documentation and bundled API schemas. Reusable NICo connections, local
evidence snapshots, and durable workflow progress help an agent carry work across
conversations. The plugin is maintained in DANTE at
`src/dsx/dsx-codex-plugin`. Its NICo skills keep their `$nico*` names.

## Package location and installation

This directory is the complete, independently installable plugin root. It lives
beside `../nico-ui`, whose Guided onboarding flow defines the onboarding skill's
step order. DANTE's `src/skills` catalog contains CLI-exported workflow skills;
this package also needs its manifest, Python helpers, tests, and references.

When registering a local marketplace entry, use `dsx-codex-plugin` and point its
source at this directory, **not the DANTE repository root**. Use Codex's
`plugin-creator` helpers to register the existing bundle, preserving its manifest.
Install `dsx-codex-plugin@<marketplace-name>` from the selected marketplace, then
start a new task to load its skills. See [development](docs/development.md) for
validation and local reloads. An existing installation of `nico-codex-plugin`
remains a separate package; disable or uninstall it when switching to DSX to avoid
duplicate `$nico*` skills. Saved connections and existing native MCP entries are
user state and remain usable during the transition.

## Demo entry point

For a separate desktop using Nemotron or another custom model provider while
keeping normal Codex/Astra available, use the
[desktop launcher](docs/codex-desktop.md). The script lives in `scripts/` and can
also be copied on its own to a demo machine.

For the NVIDIA-hosted `nvidia/thinkingmachines/inkling` backend, use the dedicated
[Inkling launcher](docs/codex-inkling.md). It creates its own persistent desktop
instance while reusing the shared launcher's isolation and credential handling.

Use `$dsx-demo` to open the ten-question picker and guided onboarding choices in
Codex. Select a question to preview it, then ask it in the current conversation;
the host may request confirmation. The same picker can start or resume the existing
`$nico-onboarding` guide. It preserves the ordered workflow and authorization checks.
The active connection appears at the top with a selector for saved connections.
Changing it scopes the picker's next requests without changing your saved default.
Each question has one **Show me the REST API calls** follow-up for a short Bash/curl
demonstration based on the answer's actual calls, with placeholder authentication.
Connection/site selection is shared with the other skills. Direct product questions
and direct onboarding invocations continue to use their existing skills.

The catalog, template, and helpers are bundled, so the installed plugin needs no
demo repository or local server. The [question evaluation suite](evals/README.md)
uses the same catalog and request builder. See [the demo guide](docs/demo.md) for
booth preparation and [development](docs/development.md) for UI verification.

## Questions about RMS, LaunchLayer, and VMaaS

Three documentation skills cover additional DSX services. They link public
sources and bundled Launch Layer/VMaaS OpenAPI snapshots, explain workflow
ownership, and distinguish contracts from live observations. LaunchLayer and VMaaS also have bounded readers described below; RMS provides
documentation guidance without a bundled live client.

| Skill | Documentation and API coverage (reviewed 2026-09-28) |
| --- | --- |
| [`$rms`](skills/rms/SKILL.md) | [RMS docs](https://docs.nvidia.com/rms/) and [protobuf schemas](https://github.com/dsx-ai-factory/nv-rms-client/tree/main/proto). Its client API is gRPC; no public REST/OpenAPI schema was found. |
| [`$launchlayer`](skills/launchlayer/SKILL.md) | [REST service guide and OpenAPI schemas](skills/launchlayer/references/api.md) for compute, VPC, provisioning, inventory, tenants, settings, and events; [DSX Exchange integration docs](https://docs.nvidia.com/dsx-exchange/agent-gateway/deployment) for public context. |
| [`$vmaas`](skills/vmaas/SKILL.md) | [Virtual-instance and VM-image REST APIs and schemas](skills/vmaas/references/api.md), with API availability distinguished from controller and guest readiness; public architecture and validation references for context. |

For example, ask how RMS firmware jobs report partial failures, how LaunchLayer
integrates with the DSX agent gateway, or which dependencies determine GPU VM
readiness, or ask for the actual Launch Layer and VMaaS OpenAPI YAML files. Nine
OpenAPI 3.1.0 snapshots are bundled: six retrieved from running services and three
from source. The [provenance manifest](docs/api-schema-provenance.json) distinguishes
those origins and records hashes. Source-only schemas have no verified match to
deployed images. A selected deployment's current served schema takes precedence;
the bundle does not configure lab endpoints or assert current service health.

## Work with NICo

Ask for an outcome:

- “Show my NICo environment and explain anything that needs attention.”
- “Why is this instance not Ready? Follow its dependencies and show the evidence.”
- “What changed since the previous healthcheck?”
- “Guide me through onboarding, reusing the resources already in this site.”
- “Resume this onboarding run and verify the next incomplete step.”

The agent discovers facts and explains the selected settings, intended action,
observed state, and result. With existing authorization and verified defaults, it
advances automatically; prompt cards collect actual missing choices or required
authorization. Inspection is read-only. Setup or a healthcheck does not authorize
provisioning. Accepted requests, resource readiness, and confirmed OS boot are
reported separately.

| Skill | Purpose |
| --- | --- |
| `$nico` | Inspect, diagnose, compare state, and select the relevant workflow |
| `$nico-connect` | Connect to an existing deployment and manage saved connections |
| `$nico-health` | Explain environment/site health with observed scope and coverage |
| `$nico-onboarding` | Guide or resume the thirteen-step NICo onboarding sequence |
| `$nico-cli` | Install/configure the NICo REST CLI (`nicocli`) when needed |

## Connect once

Invoke `$nico-connect`, for example:

> Connect this plugin to the NICo deployment on this host in MicroK8s. Verify
> read-only REST and MCP access, register its MCP server with Codex, then run a healthcheck.

The agent discovers the deployed Kubernetes MCP service and a reachable endpoint,
verifies its REST target, authentication, catalog, and an inventory call, and
registers it in Codex's native MCP configuration. It reuses existing credential
sources, collects unresolved connection choices, and saves a named record outside
the repository and plugin cache.
New installations use `~/.config/dsx-codex-plugin/connections.json`. If that file
is absent and `~/.config/nico-codex-plugin/connections.json` exists, all helpers
continue using the existing registry in place. `NICO_CONNECTIONS_FILE` overrides
both paths. This preserves saved connections, credential-source references, and
MCP registrations across the package rename without copying credentials. The
registry stores renewable credential-source references, never bearer tokens.
An explicit connection overrides the saved default; ambiguous targets require selection.

Codex's MCP entry uses a small local adapter outside the plugin cache. It forwards
reads to the deployed NICo MCP server, gets fresh credentials for each operation,
pins the saved organization, and removes secret fields before returning results.
Collection results include visible pagination and coverage information.
Registration and tools visible in the current task are verified separately:
an existing task may need a catalog refresh before the tools
appear. Once available, ordinary questions such as “Show my NICo machines” use the
matching native MCP tools for supported observational reads. The bundled MCP client
supports ongoing work while native catalog verification is pending; REST/CLI covers
capability gaps and authorized writes.

Manage connections conversationally: list them, add a deployment, select a default,
change an endpoint, or forget a local record. Forgetting a connection does not delete
NICo resources, credentials, or shared services. See the
[connection contract](skills/nico/references/connections.md) for credential sources
and endpoint lifecycle.

The bundled read client supports REST and the existing upstream MCP server without
requiring `nicocli`. The plugin's only supported NICo CLI is `nico-cli` (`nicocli`).
Connection setup discovers existing cluster services first; authorized local setup
can maintain a tunnel to a cluster-internal service. A separate local upstream MCP
process is a fallback only when no deployed server exists. Native registration and
the bundled client's observational allowlists exclude initialization and validation
actions even when upstream exposes them as GETs; server-side roles remain authoritative.

## Inspect and explain

Use `$nico-health` for a scoped healthcheck or `$nico` for a specific investigation.
Health and investigation reports retain observation time, scope, findings, and
coverage. Ordinary how-to answers lead with the workflow and integrate relevant
live examples without an audit preamble. Routine explanations aim for 150–300
words; explicit deep dives can use 500–800. Tables serve real comparisons, such as
tenant limits, rather than imposing the same deployment inventory on every answer.
Material blockers remain explicit and specific to the requested task.
For booth conversations, lead combined explanation/live questions with the live
finding and keep the explanation short. Use prepared access; a failed read stays a
scoped limitation until the docent requests maintenance. Optional saved
`presentation` settings carry booth mode, a verified UI base, and operator-declared
hardware labels by Site UUID. Reader evidence includes time, target, credential
visibility, and these labels; completed pagination does not prove fleet-wide access.
How-to answers explain the requested workflow in prose, using the selected
connection's known target and relevant resource state. All skills provide CLI,
curl, or shell commands only when the user specifically requests commands, and
then only for the requested interface or interfaces. Setup, diagnosis, and
execution reports summarize results and next steps without command transcripts.
The agent can still use commands internally to perform authorized work.

Authentication setup has its own section when needed. The agent's saved credential
source does not become a new user prerequisite: a Kubernetes-backed connection
does not add `kubectl get secret` to an ordinary tenant how-to. Existing user login,
protected CLI profiles, or privately supplied tokens can satisfy the stated role
requirements. Explicit requests for login/setup commands receive complete raw
commands, and a newly composed shell login must be verified before being called tested.
Skills never ask users to run/source a Bash file or depend on a checkout helper.

Generic examples apply when no connection exists or the user asks for them. A
known access failure is stated before dependent steps; missing identity/input
prerequisites stay explicit in conditional guidance. Tenant guidance separates
IdP roles and login, tenant initialization, provider invitation, tenant acceptance,
and later allocations. Teaching a workflow does not authorize provisioning.
Answers include relevant official guide/API links. Questions spanning other
systems identify which product owns each step and use its verified interfaces and
documentation; they do not invent NICo commands for another product's operations.
All DSX skills collect generated documentation, live nico-ui, and evidence links
in one deduplicated **Resources** list at the bottom of each response. The body
stays focused on the operational result. Live links use actual resource and Site
IDs, with encoded components and the selected deployment's UI base. See the shared
[presentation contract](skills/nico/references/response-presentation.md) and
[route table and fallbacks](skills/nico/references/ui-links.md).
Missing allocations are resource-readiness observations, not failed connection
setup. A 403 is diagnosed from its safe API reason instead of assumed to mean bad
credentials. Local snapshots let you share findings within the task without a
NICo browser login; the administration UI has its own authentication.

From the plugin root, the underlying utilities are also usable directly:

```sh
python3 scripts/nico_connections.py list
python3 scripts/nico_codex_mcp.py register --connection lab
python3 scripts/nico_read.py rest site --all
python3 scripts/nico_observe.py snapshot --connection lab --site SITE_ID --output /user/state/nico/before.json
python3 scripts/nico_observe.py diagnose --connection lab --instance INSTANCE_ID --output /user/state/nico/instance.json
python3 scripts/nico_observe.py diff /user/state/nico/before.json /user/state/nico/after.json
```

Replace example names, IDs, and paths with the selected environment. See
[evidence and observation helpers](skills/nico/references/evidence.md) for report
generation and [the demo guide](docs/demo.md) for preflight and rehearsals.
The registration command validates an already saved MCP URL; Kubernetes discovery
is part of the connection skill. Snapshot/workflow helpers retain their REST backend.
Fixture mode is explicitly synthetic and makes no NICo or credential calls.

After updating an existing installation, re-run `nico_codex_mcp.py register` for
each saved connection used by Codex. This replaces the plugin's older direct HTTP
registration and installs the current adapter. Refresh the running desktop MCP
connections afterward; see [the refresh procedure](docs/development.md#refresh-native-mcp-in-the-running-desktop).

## Provision and resume

`$nico-onboarding` follows Dante's **Guided onboarding** flow: thirteen ordered
steps from a registered Site through provider foundation, tenant capacity,
networking, and an Instance. Each step explains the selected settings and observed
state, collects only missing choices, and verifies exact resources before advancing.
Its Resources footer contains the official guide/API documentation, actual nico-ui
objects, and relevant evidence artifacts.
Existing resources are reused in sequence; an explicitly narrower request stays
within that scope. See the [step guide](skills/nico-onboarding/references/steps.md)
and [source/parity notes](skills/nico-onboarding/references/source-and-parity.md).

The workflow helper journals concrete actions and accepted IDs, checks read-back,
and preserves uncertain or pending results for resumption. It does not replace NICo
schema validation, the guided sequence, or user authorization. Core deployment
prerequisites such as FNN configuration are checked separately from advertised
Site capabilities. On a blocker, accepted resources and the next check are retained.
See [execution and resumption](skills/nico-onboarding/references/execution.md).

Questions use concise, plain-text prompt-tool cards. The immediately preceding
assistant response supplies their documentation and existing-object links in its
Resources footer; the card does not repeat them. If an eligible input surface is
missing for a required choice, dependent work pauses. Required choices have no
agent-imposed deadline. The plugin reduces duplicate narration and avoidable tool
calls, while Codex controls the display of its built-in tool activity. See
[interaction requirements](skills/nico/references/interactive-prompts.md) and
[desktop verification/recovery](skills/nico/references/desktop-prompts.md).

## LaunchLayer and VMaaS live reads

The plugin includes `launchlayer_read.py` and `vmaas_read.py` for bounded REST
observations using saved service endpoints. Connections can combine NICo and DSX
services or contain DSX services alone. Each service uses its own authentication
source and declared tenant/deployment scope. VMaaS and LaunchLayer share the
compute-provisioning endpoint; VM images use a separate service.

See [service read access](docs/service-read-access.md) for connection fields,
allowed routes, query filters, coverage, and setup. The readers report unavailable
services and incomplete reads; they do not enable missing controllers or perform
provisioning. Quota reads verify configuration, not enforcement.

## Development and validation

The plugin root contains `.codex-plugin/plugin.json`, `skills/`, bundled Python
utilities in `scripts/`, and standard-library tests in `tests/`. Architecture and
scope are described in [docs/architecture.md](docs/architecture.md).

Follow [AGENTS.md](AGENTS.md) and [the reload workflow](docs/development.md) when
editing the plugin. From the DANTE repository root, run:

```sh
just dsx-codex-plugin-test
```

Or from this plugin directory, run:

```sh
python3 -m unittest discover -s tests -v
git diff --check
```

[Behavioral evaluation scenarios](docs/evaluations.md) exercise agent decisions
separately from utility tests. Neither scripted traces nor CLI installation prove
desktop interaction or a complete live infrastructure run. The development
workflow validates and follows DANTE's commit gate. When updating a local
installation, it also prepares a cachebuster, reinstalls, and checks the actual
desktop skill picker. Newly loaded instructions require a new task to test.

For distribution, register this root using the current
[Codex plugin packaging documentation](https://developers.openai.com/plugins/build/plugins).
For an uninstalled development check, ask Codex to read `skills/nico/SKILL.md` and
use it to plan an instance investigation. Never paste credentials into chat or
store connection state in this repository.

## Sources

- [NICo REST API](https://docs.nvidia.com/infra-controller/rest-api-reference/getting-started)
- [Upstream NICo repository](https://github.com/dsx-ai-factory/infra-controller)
- [Reviewed source/version notes](skills/nico/references/api.md)
