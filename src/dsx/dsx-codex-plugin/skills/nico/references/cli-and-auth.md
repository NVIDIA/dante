<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# CLI and authentication

Source: upstream [CLI guide](https://github.com/dsx-ai-factory/infra-controller/blob/main/rest-api/cli/README.md)
and [issuer configuration](https://github.com/dsx-ai-factory/infra-controller/blob/main/rest-api/auth/README.md).
See [source/version notes](api.md).

For installing `nicocli`, configuring its CLI profile, or verifying that client's
access, execute [NICo CLI setup](../../nico-cli/SKILL.md). To add, select, or repair
a saved plugin connection, execute [connection setup](../../nico-connect/SKILL.md).
When access fails during an existing task, follow [access recovery](access-recovery.md)
and resume that task after repairing the relevant client or saved connection.

## Select the interface

For plugin queries, resolve the shared [connection registry](connections.md) first.
The bundled read client can use REST and MCP without `nicocli`. CLI configuration
is an additional client context, not the plugin's connection list.

Prefer native MCP for supported observational operations against the selected
connection; use the bundled MCP client when the task catalog is unavailable and
REST/CLI for capability gaps. Follow [interface selection](interfaces-and-mcp.md).
For an operation that needs `nicocli`, reuse an already configured
installation. Its commands come from an embedded OpenAPI spec; inspect
`nicocli --version` and resource/action `--help` before using flags from newer
documentation. Run direct commands for agent work; the TUI is for human interaction.

If installation is requested, follow upstream `rest-api/cli/INSTALL.md` and run
`make nico-cli` from `rest-api/` in a matching source checkout. Do not run the
upstream stack-reset targets merely to install or use the client.

## Resolve configuration without exposing credentials

Default config: `~/.nico/config.yaml`. Named environment files can be selected with
`--config`; `NICO_CONFIG` also selects a file. For connection values, explicit CLI
flags override environment variables, which override config values. Confirm the
effective target, not just the selected file's name.

Useful mappings: `NICO_BASE_URL` → API base URL, `NICO_ORG` → organization,
`NICO_API_NAME` → API path segment (normally `nico`), `NICO_TOKEN` → bearer token.
Supported authentication includes an existing bearer, a token command, OIDC, and
NGC API-key flows. Reuse the deployment's configured method. `nicocli login` can
persist access/refresh tokens into the selected config; keep that file private.
Do not dump config files or all environment values into task output.

**Avoid `--debug` as the default diagnostic path:** older versions log full HTTP
exchanges and active `NICO_*` values, including secrets. Newer source redacts
recognized fields, but coverage depends on version and content. TUI `env --mask`
is available for masked human inspection. Do not print a token to debug a 401.

## Command patterns

```sh
nicocli --version
nicocli site list --help
nicocli site list --all --output json
nicocli instance list --help
nicocli machine get --help
```

Place global flags before the resource, and command flags after the action:
`nicocli --config <config-path> site list --all --output json`.
Put action flags before positional resource IDs, for example
`nicocli --config <config-path> site get --output json <site-id>`.
`--all` follows list pagination; a default list can be only the first page.
For authorized create/update operations, prefer `--data-file <file>` or
`--data-file -` over constructing inline JSON containing secrets. Verify the body
against the installed command/schema before sending it.

These patterns support agent execution and explicit command requests. Show commands
only when the user asks for them, using
[the shared command presentation rules](response-presentation.md#show-commands-only-when-requested).
Include only the requested interface(s); do not append equivalent commands to
ordinary setup guidance or execution reports. When both forms are requested, keep
page scope equivalent: `--all` can make multiple requests, whereas one curl
invocation normally retrieves one page. A plugin connection is not automatically
a configured CLI profile; state any setup needed for a requested invocation.

## Verified shell authentication

For an ordinary resource how-to, name the required identity/role and existing
login or privately supplied token prerequisite in prose. A saved plugin
connection's credential source supports agent access; it does not require the user
to retrieve credentials in the same way.
Do not expand Kubernetes-backed connection internals into command instructions
unless the user asks for those commands. An authentication setup request or login
blocker alone does not request command output.

When login/token-acquisition commands are requested, show the applicable complete
raw commands inline. Never ask the user to run/source a Bash file or invoke a
helper in another checkout. Use supported tools to access the selected existing
credential store.
For requested commands using Kubernetes-backed client credentials, adapt the
[inline authentication commands](raw-shell-auth.md) to that connection; keep the
recipe in the authentication section, apart from resource commands. Other login
methods require their own verified procedure; do not invent one.

Before claiming a shell login works, run the exact displayed preparation privately
and a bounded authenticated metadata read. Successful MCP access alone does not
verify CLI/shell login. Label source-checked or conditional examples accordingly.
Keep secrets out of arguments, logs, and output. Keep token acquisition and
consumption in the same scope, or explicitly capture it for later guarded blocks.
For two identities, use separately named provider and tenant tokens; do not create
an identity or initialize a NICo entity merely to validate a how-to.

Encode OAuth form values with a real URL encoder and send them through stdin.
Emit the encoded form with `sys.stdout.write(urllib.parse.urlencode(fields))`,
not `print(...)`: a trailing newline sent by `--data-binary @-` becomes part of the
final field and can cause 401. Validate a nonempty string token, propagate
pipeline errors, and preserve TLS verification and configured trust. Explain
loopback URLs in terms of the host where the commands actually run.

## Authentication failures

For custom issuer configurations, inspect the intended issuer, organization,
roles, audience, and scopes without exposing the bearer. Current issuer guidance
allows `PROVIDER_ADMIN` and `TENANT_ADMIN`; service-account mappings grant both.
An issuer audience gate requires any configured audience, whereas configured
scopes require all scopes. Per-organization audience gates can further restrict
access. Audience validation can produce 401; scope or organization-mapping
failures can produce 403. Treat these as leads, not a diagnosis from status alone.
Do not weaken issuer validation to make a request succeed. Check the selected
realm/client against deployment configuration: CLI development defaults may not
match a Helm-installed environment.
