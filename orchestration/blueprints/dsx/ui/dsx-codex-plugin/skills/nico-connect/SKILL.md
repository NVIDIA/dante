---
name: nico-connect
description: Add and manage saved NICo deployment connections for this plugin, including reusable NICo REST access and optional LaunchLayer/VMaaS REST reads. Use for initial plugin setup, adding an environment, listing connections, changing the default or settings, and forgetting a connection.
---

<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Connect

## First action

Resolve `PLUGIN_ROOT` as the directory two levels above this `SKILL.md`; use
absolute paths derived from the installed skill, not the working directory.
The following commands are agent actions; show commands to the user only when requested.
Use the selected saved connection name for `NAME`. If none is selected, resolve the
saved default or sole connection; omit `--connection NAME` only for that resolution.

First inspect saved connection summaries without exposing credentials:

```sh
python3 "$PLUGIN_ROOT/scripts/nico_connections.py" list
```

For “list connections”, report that result. For adding or changing access, read
`../nico/references/connections.md` and follow the authorized setup below.
Listing connections does not authorize changing the default or configuring access.

Connect Codex to an existing NICo deployment so later conversations can use its
REST endpoints without repeating setup. Connections belong to the plugin, not NICo.
Adding, updating, selecting, or removing a connection changes local configuration
only. Do not create tenants, allocations, networks, machines, or instances.
For explicitly requested infrastructure setup use
[resource provisioning](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico-onboarding/SKILL.md).
Generic requests such as “add a connection to my lab” use this workflow. Reuse
existing verified target and credential-source references in the saved registry.
All live service queries use REST API calls.

Read [clear responses and resource links](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico/references/response-presentation.md).
Explain the workflow and results without curl commands by default.
Show commands only when the user explicitly requests them, using REST API examples and the shared command guidance. Summarize supporting checks and keep
authentication prerequisites separate from the resource workflow.
For instructional-only questions, follow the shared connected-stack how-to rules:
resolve existing access and ground the guidance in that stack. The setup workflow
below applies when setup is authorized.
Summarize the chosen target, setup action, and verified state; put relevant official
documentation and existing evidence links in one final Resources list.

## Interactive connection setup

Read [interactive prompts](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico/references/interactive-prompts.md). Onboarding
must guide the user through prompt cards for connection choices and proposed local
configuration when those choices are unresolved. Discover endpoints and credentials
first, then prompt for unresolved choices such as the connection name, default
selection, and required local service
setup. Show concrete discovered settings and clear options. If the user delegates
these choices within authorized setup, explain verified defaults and proceed;
otherwise resolve missing choices through a card. Preserve explicit choices and
existing authorization.
All questions go through the input tool, never inline in chat or the final response.

## Discover and manage connections

Read the [connection contract](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico/references/connections.md). Run the bundled
connection manager's `list` command first. Reuse an explicit connection, otherwise
the saved default or sole connection for discovery. Use a prompt card to resolve
an ambiguous target; reuse a target the user already selected.
An existing local MicroK8s deployment is enough context to inspect its services,
configuration and credential references; don't ask the user for fields you can derive.
Use plain language about connecting to their running NICo environment. Do not ask
about tenant capacity, networking types, or launching a server for plugin setup.

Expose connection operations conversationally:

- “List my NICo connections”: list saved names, endpoints labeled REST API, and default,
  using the [connection-target presentation guidance](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico/references/connections.md#present-connection-targets).
- “Connect to NICo on this host”: discover and add a named local connection.
- “Use the lab connection”: select it as the plugin default.
- “Change the lab endpoint”: update that connection while preserving other settings.
- “Forget the lab connection”: remove its local record; do not delete NICo resources
  or shared credentials. Removing a default clears it without choosing a replacement.

Use `scripts/nico_connections.py` from the plugin root. Pass nonsecret profiles via
`--file`; never store a token or password in the registry. Preserve other connections
and do not overwrite an existing name with `add`. Connection edits are not evidence
of live access: verify changes to routing or authentication before reporting success.
For booth setup, save only verified nonsecret `presentation` settings from the
connection contract: mode and operator-declared hardware labels by
Site UUID. Preserve existing settings and leave unverified sites unknown.

## Add LaunchLayer or VMaaS services

For a request to connect these services, follow [service read access](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/docs/service-read-access.md).
Add independent endpoints/authentication to the selected connection's `services`
map, or save a service-only connection when no NICo endpoint is needed. Preserve
existing fields and the selected default. Verify each available service through
its product reader, and report missing or unavailable services. Service-only setup
uses the same REST-only access contract with each service’s own credentials.

## Configure REST access

Resolve the REST base URL, organization/API segment, and renewable credential
source. Follow [REST endpoint discovery](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico/references/connections.md#discover-the-rest-endpoint):
inspect the selected deployment's existing Service, Ingress, and ready endpoints.
Derive a reachable address from those resources and verify that it identifies the
intended deployment. Authorized local setup may establish a loopback tunnel to an
existing service. Keep its lifecycle outside the repository and plugin cache.

Reuse existing credentials privately. Save a renewable credential-source reference,
never a bearer token. Do not deploy a control plane or reconfigure shared services
as a connection workaround. Preserve the selected target and other connection fields.

## Verify and finish

Use the saved record in a fresh subprocess without ephemeral environment tokens
or prior task state. Verify authenticated REST metadata and site inventory through
`scripts/nico_read.py`. This establishes the saved target and renewable credentials.
Run [healthcheck](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico-health/SKILL.md) using that same saved connection.
Save safe verification results/timestamps in the connection record.

Connection onboarding is complete when the selected connection can authenticate,
read the intended deployment, and be rediscovered in a later conversation. State
any unavailable REST endpoint or resource class explicitly. Missing tenant allocations
are resource-readiness observations, not failed plugin onboarding. Do not provision
resources to remove a site-filter 403. Report its sanitized reason and actual scope.

Finish with the saved connection name, default selection, verified REST target,
health findings, and a simple next prompt such as “Show my NICo machines.” If access
still requires user action, retain the connection and state the exact missing step.
Include relevant official documentation and any requested local snapshot in Resources.
