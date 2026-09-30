<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# REST, CLI, and MCP boundaries

Sources: upstream [CLI and MCP guide](https://github.com/dsx-ai-factory/infra-controller/blob/main/rest-api/cli/README.md)
and [public docs index](https://docs.nvidia.com/infra-controller/llms.txt).
See [source/version notes](api.md).

Instructional questions default to the selected stack when a connection exists;
follow [grounded how-to guidance](response-presentation.md#ground-how-to-guidance-in-the-connected-stack).
Generic/offline questions can use documentation without querying infrastructure.
Every connected question exercises the bundled readers against the selected deployment as
required by the [live inspection contract](response-presentation.md#complete-requested-live-inspection).
Use `nico_read.py` for NICo in that path, including when native MCP tools exist.
An explicit user choice of interface also takes precedence over the defaults below.
For other live operations,
resolve the selected [connection](connections.md) and use:

1. **Native NICo MCP tools** for supported observational reads when the plugin's
   registered stdio adapter matches that connection. Inspect the actual task's
   catalog and schemas;
   do not assume a tool name from a different deployment.
2. **The bundled MCP client** when the deployed server supports the read but native
   tools are missing or stale in this task. Keep working and report native catalog
   verification separately; do not describe a Python client call as a native call.
3. **REST or `nicocli`** for unsupported operations and authorized writes. The
   snapshot and durable workflow helpers still use REST for their deterministic
   collection/read-back contracts. Native registration does not change those backends.

The adapter pins `org` and `api_name` to the saved connection and removes routing
and credential arguments from the discovered tool schemas. Never supply bearer
tokens or endpoint/organization overrides. A catalog exposing those arguments may
still be using the old direct HTTP registration: re-run registration and refresh
the task's MCP connections before using it. Use the bundled client while that
upgrade is pending. Selecting another saved default does not retarget an existing
server. Follow the returned pagination and preserve partial/error coverage limits.

There are two relevant upstream MCP surfaces:

| Surface | What it provides |
| --- | --- |
| NVIDIA public documentation MCP | Documentation lookup, not infrastructure access |
| Deployed upstream `rest-api` `nico-mcp` | GET operations from embedded OpenAPI over streamable HTTP |

This plugin supplies workflow guidance, a connection registry, a read client, and
`scripts/nico_codex_mcp.py` to register the verified upstream endpoint in Codex's
native MCP configuration through a local stdio adapter. The adapter forwards the
existing upstream tools; it does not implement NICo resource operations. Connection
setup discovers the existing Kubernetes deployment before considering a local
process. See [MCP discovery and registration](connections.md#discover-the-deployed-mcp-server).

`nicocli mcp` only prints instructions. The upstream server does not load
`~/.nico/config.yaml` or perform CLI OIDC/NGC login; it expects resolved bearer
authentication and explicit connection configuration. For inherited credentials,
configure its trusted NICo base URL. Avoid passing tokens as model-visible tool
arguments; use the supported authenticated transport/configuration.

Upstream describes its GET-only surface as read-only, but HTTP method alone does
not guarantee no side effects: the documented identity retrieval endpoints can
initialize entities. Inspect operation semantics, including any validation action,
when the user's request is strictly observational. Registration enables only tools
in the bundled observational allowlist, excluding identity initialization and
validation actions. This is client selection, not a server-side role restriction.
Keep credentials in authenticated transport, and avoid returning secret-bearing
fields into reports or artifacts. Both the adapter and bundled client redact
responses before they reach the conversation. The adapter obtains a fresh login
for each operation, so a long-running task does not retain an expired login.
Native collection results include a second text block with coverage and pagination;
unknown or partial coverage cannot establish an exhaustive inventory or absence.

Provisioning continues through the authorized workflow; do not invent MCP mutation
tools or bypass its exact-resource checks. Use the documentation surface for
reference lookup; it does not establish the connected stack's state.
