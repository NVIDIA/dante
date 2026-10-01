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

Label service connection targets as REST API endpoints. In summaries,
show these service endpoints as inline code for diagnostic context; do not open
them as web previews or present them as dashboard links. A REST base URL may have
no route at `/`, even when authenticated metadata and inventory reads succeed.

For concrete NICo objects discussed in any skill, include their live nico-ui links
using the shared [object-link contract](ui-links.md). It supplies the user-selected
local demo base, supported routes, Site scope, and ID encoding. Keep official
Infra Controller documentation in the same final Resources list as the object
links, following [response presentation](response-presentation.md). These live links are
separate from REST endpoint labels and any local evidence artifact.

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
the plugin's REST credentials do not establish the user's browser session. Do not infer a UI address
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
A NICo profile contains `rest: {base_url, org, api_name}`, optional `sites`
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
no NICo REST/auth configuration. See [service read access](../../../docs/service-read-access.md)
for service fields, tenant/deployment scope, and product readers. Existing NICo
profiles remain valid.

## Discover the REST endpoint

Reuse the selected Kubernetes context and known namespace/deployment hints.
Inspect existing Services, Ingresses, and EndpointSlices to identify the REST
service and its ready backends. Read only relevant labels, addresses, port mappings,
and nonsecret settings. Inspect credentials privately through their existing source;
never dump manifests, environment variables, or Secrets into output.

Choose a reachable existing Ingress, load-balancer, or exposed Service address.
For a cluster-internal service, authorized local setup may establish a loopback
port-forward. Keep its process definition outside the repository/cache and record
its lifetime and startup dependency. Verify reachability from the execution host.
Do not change shared services or infer addresses by copying another environment.

Verify authenticated REST metadata and inventory against the intended deployment,
organization, and API segment. Record safe deployment identity and verification
results in the saved profile. Empty inventory may be valid; metadata alone does
not establish inventory access. Recheck routing/authentication after either changes.

## Read REST

For connected questions, execute the bundled readers under the
[live inspection contract](response-presentation.md#complete-requested-live-inspection).
For other observational work, follow [interface selection](rest-access.md).
The bundled client provides redaction and supports deterministic helper workflows:

```sh
python3 <plugin-root>/scripts/nico_read.py --connection lab rest metadata
python3 <plugin-root>/scripts/nico_read.py --connection lab rest site --all
python3 <plugin-root>/scripts/nico_read.py --connection lab rest machine --all --query '{"siteId":"SITE_ID"}'
python3 <plugin-root>/scripts/nico_read.py --connection lab rest instance --all
```

The bundled read client exposes a bounded inventory/health surface through explicit
REST paths. It blocks identity initialization endpoints,
validation actions, credential/routing overrides, and mutations. Use `--all` for REST
list pagination.
API reason summaries distinguish missing tenant/site association from failed login.
Secret fields in successful inventory responses are redacted before output.

This filter constrains the bundled client. It does not convert an admin credential
into a read-only credential on the server. Don't bypass the client to perform a write
under read-only scope. For a later explicitly authorized provisioning task, use the
separate resource-provisioning workflow and its verified REST execution path.
