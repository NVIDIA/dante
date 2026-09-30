---
name: nico-connect
description: Add and manage saved NICo deployment connections for this plugin, including reusable NICo REST/MCP access and optional LaunchLayer/VMaaS service reads. Use for initial plugin setup, adding an environment, listing connections, changing the default or settings, and forgetting a connection. Configuring a nicocli-only profile belongs to nico-cli.
---

<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Connect

Connect Codex to an existing NICo deployment so later conversations can use its
native MCP tools without repeating setup. Connections belong to the plugin, not NICo.
Adding, updating, selecting, or removing a connection changes local configuration
only. Do not create tenants, allocations, networks, machines, or instances.
For explicitly requested infrastructure setup use
[resource provisioning](../nico-onboarding/SKILL.md).
Generic requests such as “add a connection to my lab” use this workflow. Reuse an
existing `nicocli` profile as a credential/target source where suitable, but finish
the plugin registry and MCP setup rather than stopping at CLI configuration.

Read [clear responses and resource links](../nico/references/response-presentation.md).
Explain the workflow and results without CLI or curl commands by default.
Show commands only when the user explicitly requests them, using only the requested
interface(s) and the shared command guidance. Summarize supporting checks and keep
authentication prerequisites separate from the resource workflow.
For instructional-only questions, follow the shared connected-stack how-to rules:
resolve existing access and ground the guidance in that stack. The setup workflow
below applies when setup is authorized.
Summarize the chosen target, setup action, and verified state; put documentation,
nico-ui, and evidence links in one final Resources list. Use the shared
[object-link contract](../nico/references/ui-links.md) for concrete Sites/resources.
Saved plugin connections themselves have no NICo object detail route.

## Interactive connection setup

Read [interactive prompts](../nico/references/interactive-prompts.md). Onboarding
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

Read the [connection contract](../nico/references/connections.md). Run the bundled
connection manager's `list` command first. Reuse an explicit connection, otherwise
the saved default or sole connection for discovery. Use a prompt card to resolve
an ambiguous target; reuse a target the user already selected.
An existing local MicroK8s deployment is enough context to inspect its services,
configuration and credential references; don't ask the user for fields you can derive.
Use plain language about connecting to their running NICo environment. Do not ask
about tenant capacity, networking types, or launching a server for plugin setup.

Expose connection operations conversationally:

- “List my NICo connections”: list saved names, endpoints labeled REST API or MCP, and default,
  using the [connection-target presentation guidance](../nico/references/connections.md#present-connection-targets-and-browser-links).
- “Connect to NICo on this host”: discover and add a named local connection.
- “Use the lab connection”: select it as the plugin default.
- “Change the lab endpoint”: update that connection while preserving other settings.
- “Forget the lab connection”: remove its local record; do not delete NICo resources
  or shared credentials. Remove its matching plugin-managed Codex MCP entry with
  `codex mcp remove <server-name>` after verifying ownership and target; preserve
  unrelated entries and shared services. Removing a default clears it, without
  choosing a replacement.

Use `scripts/nico_connections.py` from the plugin root. Pass nonsecret profiles via
`--file`; never store a token or password in the registry. Preserve other connections
and do not overwrite an existing name with `add`. Connection edits are not evidence
of live access: verify changes to routing or authentication before reporting success.
For booth setup, save only verified nonsecret `presentation` settings from the
connection contract: mode, UI base URL, and operator-declared hardware labels by
Site UUID. Preserve existing settings and leave unverified sites unknown.

## Add LaunchLayer or VMaaS services

For a request to connect these services, follow [service read access](../../docs/service-read-access.md).
Add independent endpoints/authentication to the selected connection's `services`
map, or save a service-only connection when no NICo endpoint is needed. Preserve
existing fields and the selected default. Verify each available service through
its product reader, and report missing or unavailable services. Service-only setup
does not require the NICo MCP workflow below.

## Configure read access

Resolve the REST base URL, organization/API segment, credential source, and MCP
endpoint. Follow [deployed MCP discovery](../nico/references/connections.md#discover-the-deployed-mcp-server):
inspect the selected Kubernetes context's existing Deployment, Service, Ingress,
and EndpointSlices before considering a local process. Verify that the MCP server
targets the same REST deployment, organization, and API segment. Derive a reachable
endpoint from those resources; use an authorized local tunnel when needed.
Reuse the deployment's existing credentials privately.
Persist a renewable credential-source reference, not a one-time bearer.

Do not start a duplicate MCP server when a deployed server exists but is inaccessible.
Resolve its routing/access issue and preserve any verified REST access. Only if no
server exists may authorized setup use the [local MCP lifecycle](../nico/references/connections.md#local-mcp-lifecycle).
Do not deploy a control plane, write Kubernetes resources, or reconfigure a shared
MCP service. Verify MCP authentication, its observational catalog, and an inventory
result, then save the URL while preserving other connection fields.

Register that saved connection with Codex using
`scripts/nico_codex_mcp.py register --connection NAME` from the plugin root. Follow
[native registration and verification](../nico/references/connections.md#register-native-codex-mcp).
It uses a stable external runtime and renewable authentication, retaining only
allowed observational tools. Connection setup includes this local configuration;
reuse the user's existing authorization rather than asking for it again.
If CLI installation is useful, follow [CLI setup](../nico-cli/SKILL.md), but
a working bundled read client doesn't require installing a CLI.

## Verify and finish

Use the saved record in a fresh subprocess, without ephemeral environment tokens
or prior task state. Verify authenticated REST metadata and site inventory, then
MCP discovery and an authenticated inventory tool call when MCP is configured.
Inspect the actual task catalog for the registered server and perform a native
inventory call when available. Record endpoint, registration, and native tool
availability separately; a successful bundled-client call does not verify native
tools. Continue via bundled MCP if this task's catalog cannot refresh, identifying
only that missing verification as pending.
Run [healthcheck](../nico-health/SKILL.md) using that same saved connection.
Save safe verification results/timestamps in the connection record.

Connection onboarding is complete when the selected connection can authenticate,
read the intended deployment, and be rediscovered in a later conversation. State
REST/MCP verification separately if one is unavailable. Missing tenant allocations
are resource-readiness observations, not failed plugin onboarding. Do not provision
resources to remove a site-filter 403. Report its sanitized reason and actual scope.

Finish with the saved connection name, default selection, Codex MCP server name,
tested interfaces, actual task catalog status, health findings, and a simple next
prompt such as “Show my NICo machines.” If access still requires user action,
retain the connection and state the exact missing step.
Include nico-ui links for the verified Sites/resources in the final Resources list. A local
snapshot can also preserve the evidence; verified plugin access does not establish
the user's browser session.
