<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# REST service access

All live service queries use authenticated REST API calls. Resolve the selected
[connection](connections.md), then use `scripts/nico_read.py` for NICo and
`scripts/launchlayer_read.py` or `scripts/vmaas_read.py` for their saved services.
These readers share HTTP transport, credential handling, response redaction, and
bounded requests. The observation and workflow helpers use the same REST reader.
Follow the [live inspection contract](response-presentation.md#complete-requested-live-inspection)
for connected questions, including relevant resource reads and pagination.

Check the deployed API's metadata and matching OpenAPI contract before selecting
paths, filters, or fields. The saved connection pins the REST base, organization,
and API segment; callers cannot override routing or credentials through query
arguments. Use `--all` for supported collections and preserve partial/error
coverage. A completed collection covers only resources visible to its credential.

The observational allowlist excludes initialization and validation actions as well
as mutations. Some identity GETs initialize resources, so the HTTP method alone
does not establish read-only semantics. Client restrictions do not change server
roles. Credentials stay in authenticated transport and response secrets are
redacted before the result reaches the conversation.

Authorized writes use the [provisioning workflow](../../nico-onboarding/SKILL.md)
and its REST execution/read-back paths. Preserve exact-resource checks, identity,
request schemas, and authorization. For REST operations outside the observational
allowlist, verify semantics and the user's scope before execution. Never bypass
the read boundary during a read-only task.

Use [authentication](authentication.md) for renewable credential sources and
requested curl examples. Documentation retrieval does not establish live state.
If the service has no verified REST endpoint, report live access as unavailable;
do not invent an endpoint or switch to another service transport.
