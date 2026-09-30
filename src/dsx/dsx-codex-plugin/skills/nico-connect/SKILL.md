---
name: nico-connect
description: Add, select, update, or forget saved NICo and DSX service connections.
---

<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Connect

Manage local access to an existing deployment. Run `python3 ../../scripts/nico_connections.py list --brief` relative to this skill. Reuse the explicit connection, saved default, or sole record; ask only for missing choices. Read [connections](../nico/references/connections.md) for the requested operation and profile schema.

Discover nonsecret endpoint, organization and renewable credential-source references from existing configuration. Keep credentials outside chat, repository and plugin cache. Preserve unrelated fields/defaults; verify routing/authentication changes. Connection setup does not authorize infrastructure provisioning.

For NICo, discover the existing deployed MCP service and verify its target before [registration](../nico/references/connections.md#register-native-codex-mcp). Do not create a duplicate server to bypass unavailable access. Register with `../../scripts/nico_codex_mcp.py register --connection NAME`. Verify REST, bundled MCP and actual native-tool availability separately using saved state in a fresh subprocess. Read-only access can work while native discovery remains pending.

For LaunchLayer/VMaaS, follow [service setup](../../docs/service-read-access.md); endpoints/authentication are independent. Service-only connections need no NICo MCP registration. Forgetting a connection removes only its local record and verified plugin-owned registration, preserving shared credentials/services.

Finish with the saved name, default, verified interfaces, a bounded health observation and any blocker. Do not load a full health workflow just to verify access.

Answer in 150–250 words unless more detail is requested. Finish with **Resources**: relevant official documentation and verified nico-ui object links. Show commands only when requested.
