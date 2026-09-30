<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Plugin connections

All NICo skills first inspect the plugin-owned registry with:

```sh
python3 <plugin-root>/scripts/nico_connections.py list
```

Resolve `<plugin-root>` from the loaded skill's directory (two levels above
`skills/<skill-name>`); never persist an installed cache path. Default registry:
`~/.config/dsx-codex-plugin/connections.json`. `NICO_CONNECTIONS_FILE` can select
an explicit alternate registry. When the DSX registry is absent, an existing
`~/.config/nico-codex-plugin/connections.json` is reused in place by every helper.
If both exist, DSX takes precedence; set `NICO_CONNECTIONS_FILE` to select the
older registry explicitly. This is user state shared across conversations,
not a NICo resource, workspace file, or file inside the plugin cache.

Selection: explicit `--connection NAME`, saved default, then sole connection.
Multiple records without a default require selection. The current user's target
overrides a default. Never silently retarget a connection. `use NAME` changes the
plugin default; passing `--connection` makes only that invocation explicit.

## Present connection targets and browser links

Label connection targets by interface: REST API or MCP. In summaries,
show these service endpoints as inline code for diagnostic context; do not open
them as web previews or present them as dashboard links. A REST base URL may have
no route at `/`, even when authenticated metadata and inventory reads succeed.

For concrete NICo objects discussed in any skill, include their live nico-ui links
using the shared [object-link contract](ui-links.md). It supplies the user-selected
local demo base, supported routes, Site scope, and ID encoding. Keep official
Infra Controller documentation in the same final Resources list as the object
links, following [response presentation](response-presentation.md). These live links are
separate from REST/MCP endpoint labels and any local evidence artifact.

For cluster-state and health requests, present the results in the conversation.
When a linked report or preview would help, prefer a local, self-contained Markdown
or HTML snapshot built from the sanitized authenticated results. Include observation
time, scope, and coverage limits; identify it as a snapshot. It should open without
a NICo login and make no live API calls. Keep credentials, tokens, and secret-bearing
response fields out of the artifact. Link the local file in Resources; do not publish
cluster data to a remote host merely to provide a link.

When a UI URL has not already been supplied for the selected deployment, discover
it from the deployment's service/configuration or matching documentation. Verify
that it serves the expected NICo UI or login page. Report a sign-in requirement when observed;
do not assume the configured local demo needs another login. An HTTP 200 serving
the UI shell or login page does not establish authenticated browser access;
the plugin's REST/MCP credentials do not establish the user's browser session. Do not infer a UI address
by changing an API port or assume the API root serves it. If no browser URL is
verified, omit the dashboard link; UI discovery is not a prerequisite for an API
healthcheck or connection setup.

If asked for a live UI link that avoids login, check the deployment's documented
session/SSO support before promising a sign-in handoff. Do not embed passwords,
bearer/refresh tokens, or service-account credentials in links or generated pages,
or disable authentication to make a preview work. If no supported handoff exists,
explain that the live UI needs its own login and provide the local snapshot for
viewing the requested state without signing in.

## Manage

```sh
python3 <plugin-root>/scripts/nico_connections.py list
python3 <plugin-root>/scripts/nico_connections.py show lab
python3 <plugin-root>/scripts/nico_connections.py add lab --file /path/to/nonsecret-profile.json
python3 <plugin-root>/scripts/nico_connections.py update lab --file /path/to/nonsecret-profile.json
python3 <plugin-root>/scripts/nico_connections.py use lab
python3 <plugin-root>/scripts/nico_connections.py remove lab
```

`update` replaces only that record: load and preserve its other fields when changing
one setting. `remove` forgets local configuration; it does not remove NICo resources,
credentials, or services. The manager never calls NICo. Atomic writes use private
permissions. Don't show raw registry contents; `list`/`show` omit credential sources.

Registry format is `{ "version": 1, "default": "lab", "connections": {"lab": PROFILE} }`.
A NICo profile contains `rest: {base_url, org, api_name}`, optional `mcp: {url}` and `sites`
(site ID strings), and one supported `auth` object:

- `type: kubernetes_client_credentials`: `kubectl` (absolute executable path),
  `context`, `namespace`, `secret_name`, `secret_key`, `token_url`, `client_id`.
  The client reads that exact existing Kubernetes Secret privately and exchanges
  it for a fresh bearer. This neither creates nor modifies a Kubernetes object.
- `type: token_command`: `command`, an argv array beginning with the absolute path
  of a trusted helper that emits a bearer. Review/configure that local helper;
  do not put secret arguments in the registry. No shell evaluation is used.

Optional `description`, `deployment`, and `verification` record nonsecret context
and observed checks. They are not credentials, a substitute for current evidence,
or authorization to change infrastructure. HTTPS is required except for HTTP on
loopback for local development. Tokens are acquired per client invocation and never
persisted by these scripts. Profiles must not contain bearer tokens or passwords.

Optional `presentation` is included in safe connection summaries and NICo reader
observations. It accepts `mode` (`operator` or `booth`), a verified `ui_base_url`
(HTTP(S), no credentials/query/fragment), and `site_hardware` (Site UUIDs mapped to
`simulated`, `virtual`, `physical`, or `unknown`). Verify the UI belongs to this
deployment before saving it. Hardware labels record an operator declaration;
they do not independently attest physical hardware. Do not infer them from names.
Booth mode uses prepared access and leaves connection maintenance to an explicit
request. Preserve these fields when updating endpoints or authentication.

Profiles may additionally contain a `services` map for independent LaunchLayer
and VMaaS endpoints. A profile containing only services is also valid; it needs
no NICo REST/auth or MCP configuration. See [service read access](../../../docs/service-read-access.md)
for service fields, tenant/deployment scope, and product readers. Existing NICo
profiles remain valid.

## Discover the deployed MCP server

During connection setup, first reuse the selected Kubernetes context and known
NICo namespace/deployment hints. Inspect Deployments, Services, Ingresses, and
EndpointSlices to find the deployed `nico-mcp` workload and its ready backends.
Do not assume a namespace, port, or `/mcp` URL from a previous environment. Read
only the relevant labels, addresses, port mappings, readiness, and allowlisted
nonsecret settings. Inspect credentials privately through their existing source;
never dump manifests, all environment variables, or Kubernetes Secrets into output.

Verify the MCP server's pinned REST destination, organization, and API segment
against the selected REST connection. A cluster DNS URL and a localhost tunnel
can identify the same REST service: establish that mapping from Kubernetes routing
and authenticated metadata/inventory, not string equality alone. Record safe
deployment identity and endpoint evidence in the connection's `deployment` and
`verification` metadata. A responding MCP endpoint does not prove that it targets
the intended environment.

Choose a reachable existing Ingress, load-balancer, or exposed Service address.
For a cluster-internal Service, authorized local connection setup may establish a
loopback port-forward to that existing Service. Keep its service/process definition
outside the repository/cache, record its lifetime and startup dependency, and
verify reachability from the Codex host. Do not mutate Kubernetes or expose a new
public listener. Finding a deployed server that is inaccessible is a routing or
access problem, not evidence that another server should be started.

Verify authenticated REST metadata and inventory, the MCP catalog, and an allowed
MCP inventory result using renewable authentication. Empty inventory may be valid;
tool discovery alone is insufficient. Save the discovered MCP URL with the
connection manager, preserving the record's other fields. Then register it below.

## Register native Codex MCP

For authorized connection setup, register the verified saved endpoint:

```sh
python3 <plugin-root>/scripts/nico_codex_mcp.py register --connection lab
```

The helper does not discover Kubernetes or choose an endpoint. It verifies the
saved connection's catalog and an observational inventory call before editing
Codex configuration. It installs a stable stdio adapter outside the plugin cache
and registers its command with an `enabled_tools` observational allowlist. The
adapter discovers and calls the existing upstream HTTP MCP tools through the
bundled reader. Every operation validates the saved target, obtains fresh
credentials, pins organization/API arguments, and redacts the response. It also
puts pagination and collection coverage into visible tool text. It preserves
unrelated configuration.
Optional `--codex-home PATH` and `--runtime-dir PATH` select explicit user-owned
locations; normal setup uses the current Codex home and an immutable runtime under
`~/.local/share/dsx-codex-plugin/mcp/`. Server names use `nico-<connection>`.
Tokens belong only in authenticated upstream transport, never TOML, registry
entries, tool arguments, or chat. Old direct HTTP registrations using
`http_headers_helper` must be replaced by re-running this command and refreshing
the running desktop. Until that migration is verified, use the bundled reader.

Keep four separate evidence claims: endpoint verification, saved connection,
Codex MCP configuration, and tools visible in the actual task catalog. Use the
returned server name to inspect Codex registration without dumping unrelated
configuration; then discover its tools through the task's tool surface and perform
an allowed native inventory call. A CLI/backend catalog is separate evidence from
the desktop task's tools. Refresh the running backend when registration succeeds
but task tools remain absent; the [verified desktop procedure](../../../docs/development.md#refresh-native-mcp-in-the-running-desktop)
can update an existing task without creating a new one. If the current task cannot refresh its catalog, report
that verification as pending and use the bundled MCP client for current work.
Do not create or submit a new task just to prove discovery without user request.
Newly loaded skill instructions likewise require separate fresh-task verification.

Re-run registration after changes to the MCP endpoint, target, credential source,
supported catalog, or plugin runtime scripts. The installed runtime is immutable;
reinstalling the plugin alone does not update an existing MCP registration.
Selecting the plugin default does not retarget other native
servers; use only the registration matching the selected record. Removing a saved
record does not automatically remove its Codex entry or stop any shared service.
For a user-requested forget operation, verify the matching plugin-managed entry
and use `codex mcp remove <server-name>` as well as removing the registry record.

## Read REST and MCP

For connected questions, execute the bundled readers under the
[live inspection contract](response-presentation.md#complete-requested-live-inspection).
For other observational work, follow [interface selection](interfaces-and-mcp.md).
The bundled client provides redaction and supports deterministic helper workflows:

```sh
python3 <plugin-root>/scripts/nico_read.py --connection lab rest metadata
python3 <plugin-root>/scripts/nico_read.py --connection lab rest site --all
python3 <plugin-root>/scripts/nico_read.py --connection lab rest machine --all --query '{"siteId":"SITE_ID"}'
python3 <plugin-root>/scripts/nico_read.py --connection lab rest instance --all
python3 <plugin-root>/scripts/nico_read.py --connection lab mcp tools
python3 <plugin-root>/scripts/nico_read.py --connection lab mcp call nico_get_all_site --arguments '{}'
```

The bundled read client exposes a bounded inventory/health surface through explicit
REST paths and upstream MCP tool names. It blocks identity initialization endpoints,
validation actions, credential/routing overrides, and mutations. Use `--all` for REST
list pagination. MCP calls return the upstream page; follow the tool's page schema.
API reason summaries distinguish missing tenant/site association from failed login.
Secret fields in successful inventory responses are redacted before output.

This filter constrains the bundled client. It does not convert an admin credential
into a read-only credential on the server. Don't bypass the client to perform a write
under read-only scope. For a later explicitly authorized provisioning task, use the
separate resource-provisioning workflow and its verified CLI/REST execution path.

## Local MCP lifecycle

Discover the deployed server first. Only if none exists and local connection setup
is authorized, build the deployed version's `rest-api/mcp/cmd/nico-mcp` into user-owned
storage outside the repository/cache. Match its source revision. Configure a
user-owned service on an available loopback port with explicit `--base-url`, `--org`,
`--api-name`, and no default bearer or debug mode. The client forwards each fresh
bearer in the MCP Authorization header. Upstream forwards it only to the pinned REST
base URL. Keep the service name, binary path and source revision in `deployment`.
Verify tool discovery and an actual authenticated tool result, not discovery alone.

A local user service should be restartable across conversations. Registry removal
doesn't implicitly stop it because other connections can use it. Stop/remove local
services only when that lifecycle action is requested. If user services are not
available, state the chosen process lifetime and remaining startup dependency.
