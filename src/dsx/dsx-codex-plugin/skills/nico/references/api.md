<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Sources and version selection

Reviewed 2026-09-16. These are curated operational notes, not a vendored API
specification. Match documentation to the deployed REST/Core release and the
installed CLI's embedded schema before executing version-sensitive commands.

## Authoritative sources

- [Public documentation home](https://docs.nvidia.com/infra-controller/documentation/home)
  announces the September 4, 2026 move to `dsx-ai-factory/infra-controller`.
- [Current repository](https://github.com/dsx-ai-factory/infra-controller).
  The separate `NVIDIA/infra-controller-rest` repository is archived; use the
  monorepo's `rest-api/` directory for current development.
- [REST overview](https://github.com/dsx-ai-factory/infra-controller/blob/main/rest-api/README.md)
  explains deployment topology and REST/Core compatibility.
- [CLI guide](https://github.com/dsx-ai-factory/infra-controller/blob/main/rest-api/cli/README.md)
  covers configuration, authentication, commands, bootstrap, and upstream MCP.
- [Issuer configuration](https://github.com/dsx-ai-factory/infra-controller/blob/main/rest-api/auth/README.md)
  explains claim mapping and authentication failures.
- [OpenAPI schema](https://github.com/dsx-ai-factory/infra-controller/blob/main/rest-api/openapi/spec.yaml)
  supplies operation IDs, paths, query parameters, and request/response schemas.
- [OpenAPI maintenance](https://github.com/dsx-ai-factory/infra-controller/blob/main/rest-api/openapi/README.md)
  describes schema linting and client generation.
- [REST getting started](https://docs.nvidia.com/infra-controller/rest-api-reference/getting-started)
  describes provider, tenant, and service-account workflows.
- [Resource relationships](https://docs.nvidia.com/infra-controller/rest-api-reference/resource-overview).
- [Example API workflows](https://docs.nvidia.com/infra-controller/rest-api-reference/example-rest-api-workflows)
  are illustrations; do not reuse sample credentials, IDs, image URLs, or historical
  response shapes as deployment defaults.

## Retrieval and provenance

Public pages support a `.md` suffix. The
[documentation index](https://docs.nvidia.com/infra-controller/llms.txt) currently
lists only a small top-level subset; follow links from relevant pages as needed.
The docs advertise a documentation MCP endpoint at
`https://docs.nvidia.com/infra-controller/_mcp/server`; it provides documentation
access, not credentials or control of a NICo deployment.

The upstream HEAD observed during this review was
`bb31acac1591dfafbf3880daec6d0fb9ed2acc25`. The OpenAPI schema was fetched at that
commit; README sources were fetched from `main` on the review date. For reproducible
future work, select a release/ref and replace `main` in source links with that ref.
Public docs are rolling content and may differ from both the checkout and deployment.

Known discrepancy: public getting-started instructions describe manually creating
Site IP Blocks; the current CLI bootstrap guide describes automatic discovery from
site fabric prefixes. See [provisioning](provisioning.md) before choosing a path.

To refresh these notes, inspect upstream changes to the relevant documents and
schema, update only affected workflows, and record the new review date/ref. Validate
command examples against the matching CLI help. Do not silently resolve differences
by assuming the newest repository behavior is deployed everywhere.
