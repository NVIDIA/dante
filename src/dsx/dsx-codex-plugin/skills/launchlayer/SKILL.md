---
name: launchlayer
description: Answer questions about NVIDIA DSX LaunchLayer (Launch Layer), its documented integrations, and its relationship to NICo and VMaaS. Use for LaunchLayer architecture, workflow, REST API, OpenAPI schema, and live service inspection questions.
---

<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# LaunchLayer

Handle questions about LaunchLayer in the NVIDIA DSX context. Distinguish this
product from unrelated web-app builders and Steam launchers with the same name.
For REST API questions, read the [service API guide](references/api.md) and only
the relevant bundled OpenAPI schema. The bundle contains observed deployment
contracts and source snapshots; the public references below provide integration
context. They are different kinds of evidence.

## Public sources and coverage

| Source | Use and limit |
| --- | --- |
| [DSX Exchange documentation](https://docs.nvidia.com/dsx-exchange/) | Event bus and agent gateway context |
| [Event bus pre-deployment](https://docs.nvidia.com/dsx-exchange/pre-deployment) | Includes LaunchLayer account/key-generation integration examples |
| [Agent gateway deployment](https://docs.nvidia.com/dsx-exchange/agent-gateway/deployment) | Includes LaunchLayer MCP discovery examples; does not guarantee a deployed tool catalog |
| [DSX Exchange source](https://github.com/dsx-ai-factory/dsx-exchange) | Public implementation and versioned integration configuration |
| [Launch-layer notification file](https://github.com/dsx-ai-factory/dsx-exchange/blob/main/schemas/asyncapi/launch-layer/notifications.yaml) | At review time this contained only license comments, with no usable event schema |
| [NVIDIA IaaS reference architecture](https://docs.nvidia.com/dsx/ncp/part-1-software-reference-guide/infrastructure-as-a-service) | Generic control-plane, compute, networking, and storage responsibilities; not LaunchLayer-specific behavior |

Source review: 2026-09-28. No standalone public LaunchLayer documentation site,
product repository, or REST/OpenAPI schema was found in searches of NVIDIA and
dsx-ai-factory GitHub repositories and NVIDIA documentation. The linked integration
examples are public documentation about LaunchLayer integration, not a replacement
for its product guide. AsyncAPI describes messaging and is not REST OpenAPI; the
notification file above is currently a placeholder even for messaging. This public
documentation gap does not mean the product lacks REST APIs: the bundled
[OpenAPI snapshots](references/api.md#schema-catalog) cover individual services.

## Answer questions within the available evidence

- Read the relevant bundled schema for exact REST questions; fetch a public guide
  when the question needs architecture or integration context. Use the deployment's
  version when available and label general architecture as such. Do not infer
  resource kinds, lifecycle states, quotas, endpoint paths, or authentication
  requirements from product names or neighboring APIs.
- For a workflow spanning systems, identify which step belongs to LaunchLayer,
  [NICo](../nico/SKILL.md), or [VMaaS](../vmaas/SKILL.md), using verified product
  documentation or observed interfaces. A NICo instance or allocation does not
  establish LaunchLayer request completion or VM readiness.
- For exact API guidance, identify the service and schema provenance, then inspect
  `paths`, referenced request/response models, security, and `servers`. Prefer the
  selected deployment's served schema when available; source-only snapshots are
  fallback contracts with an unverified runtime match. Follow the API guide for
  schema serving, endpoint discovery, and version differences.
- When asked for schemas, provide the actual relevant YAML file links and any
  verified live schema/Swagger URLs. Separate Launch Layer and VMaaS API tables
  when both are requested, explaining the shared compute-provisioning service.
  Do not answer with only the public documentation gap or unrelated NICo schemas.
- A gateway configuration example is not evidence that LaunchLayer MCP tools are
  connected. Inspect the actual available catalog before claiming live access.
  For live REST reads, follow [service read access](../../docs/service-read-access.md)
  and use `scripts/launchlayer_read.py` with the selected connection and service.
  Resolve saved services before declaring access unavailable. Do not route these
  operations through `nico_read.py`; service endpoints and authentication are separate.
- Treat documentation questions as explanation, without starting deployment,
  account setup, or resource creation. For a live investigation, reuse existing
  authorized access, distinguish observations from hypotheses, and state what
  cannot be checked. Keep credentials out of responses and stored artifacts.

Cite the schema or guide actually used and explain its coverage briefly. Provide
commands only when requested and supported by a verified interface. If the user
provides a newer public product guide or schema, use it and identify its version;
the dated discovery gap above is not proof that no public source can exist.
