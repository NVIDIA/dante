<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Plugin connections

Use an explicitly selected connection directly in the reader. If no connection
was selected and its default or sole entry is not already known, inspect the
plugin-owned registry with:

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

## Present connection targets

Label connection targets as REST API endpoints, using inline code when needed.
For requested reports, a local snapshot may preserve sanitized results, observation
time, scope, and coverage. Save one only when requested or needed for a durable
workflow and the destination is writable. Ordinary questions use reader stdout;
they require no evidence file. Never publish cluster data merely to provide a link.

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
observations. Use `mode` (`operator` or `booth`) and `site_hardware` (Site UUIDs
mapped to `simulated`, `virtual`, `physical`, or `unknown`). Hardware labels record
an operator declaration;
they do not independently attest physical hardware. Do not infer them from names.
Booth mode uses prepared access and leaves connection maintenance to an explicit
request. Preserve these fields when updating endpoints or authentication.

Profiles may additionally contain a `services` map for independent LaunchLayer
and VMaaS endpoints. A profile containing only services is also valid; it needs
no NICo REST/auth configuration. See [service read access](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/docs/service-read-access.md)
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
[live inspection contract](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico/references/response-presentation.md#complete-requested-live-inspection).
For other observational work, follow [interface selection](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico/references/rest-access.md).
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
