<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# REST service access

All live service queries use authenticated REST API calls. Resolve the selected
[connection](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico/references/connections.md), then use `scripts/nico_read.py` for NICo and
`scripts/launchlayer_read.py` or `scripts/vmaas_read.py` for their saved services.
These readers share HTTP transport, credential handling, response redaction, and
bounded requests. The observation and workflow helpers use the same REST reader.
Follow the [live inspection contract](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico/references/response-presentation.md#complete-requested-live-inspection)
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

Authorized writes use the [provisioning workflow](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico-onboarding/SKILL.md)
and its REST execution/read-back paths. Preserve exact-resource checks, identity,
request schemas, and authorization. For REST operations outside the observational
allowlist, verify semantics and the user's scope before execution. Never bypass
the read boundary during a read-only task.

Use [authentication](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico/references/authentication.md) for renewable credential sources and
requested curl examples. Documentation retrieval does not establish live state.
If the service has no verified REST endpoint, report live access as unavailable;
do not invent an endpoint or switch to another service transport.

## Named inventory and compact evidence

For common inventory reads, run `scripts/nico_read.py --connection NAME list RESOURCE`
from the resolved plugin root. Supported names are `sites`, `tenants`, `machines`,
`instances`, `allocations`, `instance-types`, `ip-blocks`, `expected-machines`, `vpcs`,
`vpc-prefixes`, and `operating-systems`. The command maps these names to allowlisted
REST routes and follows pagination automatically. `--site SITE_UUID` is supported
for site-filterable collections; resolve names with `list sites` first. Tenant
accounts remain organization-wide.

Named lists project at most 20 rows, include status counts over all collected rows,
and preserve `complete`, pagination errors, observation scope, and a request ledger.
Projection omissions do not change collection coverage. Use `--output /absolute/new/file.json`
to save full sanitized evidence privately, then read the required fields from that
file when all rows or omitted details are needed. A new path is required; evidence
is never overwritten. Without a saved file, use documented detail reads for omitted
fields. Raw `rest PATH` output remains available; add `--summary` for projection.
LaunchLayer and VMaaS readers support the same `--summary` and `--output` options.
A partial collection carrying an error returns a nonzero exit code with its evidence.
