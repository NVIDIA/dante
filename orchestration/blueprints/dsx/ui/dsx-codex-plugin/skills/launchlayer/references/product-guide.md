<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# launchlayer product and API research

For architecture, integrations, exact APIs and investigations beyond the focused inspection guidance.

## Public sources and coverage

| Source | Use and limit |
| --- | --- |
| [DSX Exchange documentation](https://docs.nvidia.com/dsx-exchange/) | Event bus and agent gateway context |
| [Event bus pre-deployment](https://docs.nvidia.com/dsx-exchange/pre-deployment) | Includes LaunchLayer account/key-generation integration examples |
| [Agent gateway deployment](https://docs.nvidia.com/dsx-exchange/agent-gateway/deployment) | Describes integration architecture; does not establish live service access |
| [DSX Exchange source](https://github.com/dsx-ai-factory/dsx-exchange) | Public implementation and versioned integration configuration |
| [Launch-layer notification file](https://github.com/dsx-ai-factory/dsx-exchange/blob/main/schemas/asyncapi/launch-layer/notifications.yaml) | At review time this contained only license comments, with no usable event schema |
| [NVIDIA IaaS reference architecture](https://docs.nvidia.com/dsx/ncp/part-1-software-reference-guide/infrastructure-as-a-service) | Generic control-plane, compute, networking, and storage responsibilities; not LaunchLayer-specific behavior |

The bundled API guide records schema origins and version limits. Use it for
contract details; the public sources provide architectural context. Teach
capabilities supported by those contracts without leading with the history of
public-documentation searches. Review newer sources when the question needs them.

## Answer questions within the available evidence

- Read the relevant bundled schema for exact REST questions; fetch a public guide
  when the question needs architecture or integration context. Use the deployment's
  version when available and distinguish architecture from deployment behavior.
  Do not infer
  resource kinds, lifecycle states, quotas, endpoint paths, or authentication
  requirements from product names or neighboring APIs.
- For a workflow spanning systems, identify which step belongs to LaunchLayer,
  [NICo](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico/SKILL.md), or [VMaaS](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/vmaas/SKILL.md), using verified product
  documentation or observed interfaces. A NICo instance or allocation does not
  establish LaunchLayer request completion or VM readiness.
- For exact API guidance, identify the service and schema provenance, then inspect
  `paths`, referenced request/response models, security, and `servers`. Prefer the
  selected deployment's served schema when available; source-only snapshots are
  fallback contracts. Explain a mismatch when it affects the requested operation.
  Follow the API guide for schema serving, endpoint discovery, and version differences.
- When asked for schemas, provide the actual relevant YAML file links and any
  verified live schema/Swagger URLs. Separate Launch Layer and VMaaS API tables
  when both are requested, explaining the shared compute-provisioning service.
  Do not answer with only the public documentation gap or unrelated NICo schemas.
- A gateway configuration example does not establish live REST access. Verify the
  selected service endpoint through the bundled REST reader.
- Treat documentation questions as explanation, without starting deployment,
  account setup, or resource creation. For a live investigation, reuse existing
  authorized access, distinguish observations from hypotheses, and state what
  cannot be checked. Keep credentials out of responses and stored artifacts.

Cite the schema or guide actually used and explain its coverage briefly. Provide
commands only when requested and supported by a verified interface. If the user
provides a newer product guide or schema, use it and identify its version.
