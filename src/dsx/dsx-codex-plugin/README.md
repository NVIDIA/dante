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
duplicate `$nico*` skills. Saved REST connections are user state and remain usable during the transition.

## Demo entry point

For a separate desktop using Nemotron or another custom model provider while
keeping normal Codex/Astra available, use the
[desktop launcher](docs/codex-desktop.md). The script lives in `scripts/` and can
also be copied on its own to a demo machine. From the complete plugin directory,
`--dsx-connection NAME` preconfigures any custom model instance with an independent
copy of a saved DSX connection and selects its default for future tasks.

Use `$dsx-demo` to open the ten-question picker and guided onboarding choices in
Codex. Select a question to preview it, then ask it in the current conversation;
the host may request confirmation. The same picker can start or resume the existing
`$nico-onboarding` guide and list allocated tenant instances with **Undo onboarding**.
It preserves the ordered workflow and authorization checks.
The active connection appears at the top with a selector for saved connections.
Changing it scopes the picker's next requests without changing your saved default.
Each question has one **Show me the REST API calls** button that submits the original
question plus a request for a short Bash/curl demonstration of the answer's actual
calls, with placeholder authentication. No prior answer is required.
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
| [`$rms`](skills/rms/SKILL.md) | [RMS docs](https://docs.nvidia.com/rms/) and [protobuf schemas](https://github.com/dsx-ai-factory/nv-rms-client/tree/main/proto). Documentation only; no verified RMS REST endpoint is configured. |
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
| `$nico-onboarding-undo` | Choose an allocated tenant Instance to release, preserving the foundation |

## Connect once

Invoke `$nico-connect`, for example:

> Connect this plugin to the NICo deployment on this host in MicroK8s. Verify
> authenticated REST access, then run a healthcheck.

The agent discovers the deployment's REST endpoint, verifies its target and
renewable credential source, and saves a named connection outside the repository
and plugin cache. NICo, LaunchLayer, and VMaaS queries use authenticated REST API
calls through the bundled readers. Authorized NICo writes also use REST.

New installations use `~/.config/dsx-codex-plugin/connections.json`. If absent,
helpers reuse `~/.config/nico-codex-plugin/connections.json` in place.
`NICO_CONNECTIONS_FILE` overrides both paths. Registries store credential-source
references, never bearer tokens. An explicit connection overrides the default;
ambiguous targets require selection.

Manage connections conversationally: list them, add a deployment, select a default,
change an endpoint, or forget a local record. Forgetting a connection does not delete
NICo resources, credentials, or shared services. See the
[connection contract](skills/nico/references/connections.md) for credential sources
and endpoint lifecycle. Authorized local setup may maintain a loopback tunnel to
an existing REST service when it is cluster-internal.

The readers exclude initialization and validation actions even when exposed as GETs.
They redact secret fields and retain pagination and coverage limits. Server roles
remain authoritative. If a service lacks a verified REST endpoint, the plugin
reports live access as unavailable and uses documentation for product guidance.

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
`presentation` settings carry booth mode and operator-declared
hardware labels by Site UUID. Reader evidence includes time, target, credential
visibility, and these labels; completed pagination does not prove fleet-wide access.
How-to answers explain the requested workflow in prose, using the selected
connection's known target and relevant resource state. All skills provide curl or shell commands only when the user specifically
requests commands. Service examples use REST API calls. Setup, diagnosis, and
execution reports summarize results and next steps without command transcripts.
The agent can still use commands internally to perform authorized work.

Authentication setup has its own section when needed. The agent's saved credential
source does not become a new user prerequisite: a Kubernetes-backed connection
does not add `kubectl get secret` to an ordinary tenant how-to. Existing user login,
protected credential sources, or privately supplied tokens can satisfy the stated role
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
All DSX skills collect official documentation and existing evidence links in one
deduplicated **Resources** list at the bottom of each response. See the shared
[presentation contract](skills/nico/references/response-presentation.md). Ordinary
questions use `nico_read.py --connection NAME inspect TOPIC` to collect, join and
aggregate the relevant evidence once. Topics cover tenants, network, capacity,
VMs, quotas, ingestion, maintenance impact, bring-up, health and current failures.
The result includes a curated workflow and source references, so ordinary answers
need no CLI/schema discovery. Counts use every collected row; detail samples,
incomplete coverage and unavailable health remain explicit. One focused follow-up
is allowed for a requested fact still missing. Reader stdout suffices; no evidence
file is required. Health questions stop at current NICo inventory unless the user
requests deeper diagnostics or another service.

Missing allocations are resource-readiness observations, not failed connection
setup. A 403 is diagnosed from its safe API reason instead of assumed to mean bad
credentials. Local snapshots let you share findings within the task without a
NICo browser login; the administration UI has its own authentication.

From the plugin root, the underlying utilities are also usable directly:

```sh
python3 scripts/nico_connections.py list
python3 scripts/nico_read.py rest site --all
python3 scripts/nico_read.py --connection lab inspect health
python3 scripts/nico_read.py --connection lab inspect network --site SITE_ID
python3 scripts/nico_observe.py snapshot --connection lab --site SITE_ID --output /user/state/nico/before.json
python3 scripts/nico_observe.py diagnose --connection lab --instance INSTANCE_ID --output /user/state/nico/instance.json
python3 scripts/nico_observe.py diff /user/state/nico/before.json /user/state/nico/after.json
```

Replace example names, IDs, and paths with the selected environment. See
[evidence and observation helpers](skills/nico/references/evidence.md) for report
generation and [the demo guide](docs/demo.md) for preflight and rehearsals.
Snapshot and workflow helpers share the REST reader. Fixture mode is explicitly
synthetic and makes no NICo or credential calls.

## Provision and resume

`$nico-onboarding` follows Dante's **Guided onboarding** flow: thirteen ordered
steps from a registered Site through provider foundation, tenant capacity,
networking, and an Instance. Each step explains the selected settings and observed
state, collects only missing choices, and verifies exact resources before advancing.
Its Resources footer contains the official guide/API documentation and relevant evidence artifacts.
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
assistant response supplies their documentation links in its
Resources footer; the card does not repeat them. If an eligible input surface is
missing for a required choice, dependent work pauses. Required choices have no
agent-imposed deadline. The plugin reduces duplicate narration and avoidable tool
calls, while Codex controls the display of its built-in tool activity. See
[interaction requirements](skills/nico/references/interactive-prompts.md) and
[desktop verification/recovery](skills/nico/references/desktop-prompts.md).

## Reset and repeat onboarding

Ask “Use `$nico-onboarding-undo` to let me choose an instance to release,” or
choose **Undo onboarding** in the demo picker. It lists live allocated tenant
Instances with tenant, Site, status, and Machine, then lets you select one for
termination. It works without an onboarding journal. Opening the list does not
authorize deletion; a concrete release selection can supply that authorization.

Release deletes only the selected Instance and waits until its Machine is
Ready/Reset and Unallocated. Tenant relationships, compute/network Allocations,
VPCs, address space, OS registrations, fabric and Machine/type associations stay
in place. Keep the release record and previous journals, then start a new onboarding
journal. The full thirteen-step guide verifies and reuses the foundation before
launching a fresh Instance at Step 13. This repeats the walkthrough and launch;
it does not recreate the foundation each time or restore terminated guest disks.

Full saved-run rollback remains available only on an explicit request to remove
that run's resources. It requires proven ownership, preserves pre-existing resources,
and retains its discovery/invitation restoration limits. See
[Undo onboarding](skills/nico-onboarding-undo/SKILL.md).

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
