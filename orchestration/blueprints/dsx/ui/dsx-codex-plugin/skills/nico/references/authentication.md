<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# REST authentication

Use the selected [saved connection](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico/references/connections.md) and its renewable credential
source for all service reads. To add, select, or repair a saved connection, follow
[connection setup](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico-connect/SKILL.md). When access fails during authorized
live work, follow [access recovery](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico/references/access-recovery.md) and resume the original task.

Resolve the REST base, organization, API segment, and identity from that connection.
Keep credential sources outside the plugin, and never print tokens or raw profiles.
The bundled reader supports a trusted token command or Kubernetes-backed client
credentials exchanged at the configured OAuth endpoint. Credential acquisition is
separate from service queries, which always use REST.

Check API metadata and the deployed OpenAPI schema before version-sensitive calls.
Use [REST access](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico/references/rest-access.md) for observational boundaries and the separate
provisioning workflow for authorized writes. HTTP authentication failures should
retain safe status/reason summaries without exposing request or response secrets.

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
[inline authentication commands](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico/references/raw-shell-auth.md) to that connection; keep the
recipe in the authentication section, apart from resource commands. Other login
methods require their own verified procedure; do not invent one.

Before claiming a shell login works, run the exact displayed preparation privately
and a bounded authenticated metadata read. Successful bundled-reader access alone does not
verify a separately written shell login. Label source-checked or conditional examples accordingly.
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
realm/client against deployment configuration; do not assume development defaults
match the selected environment.
