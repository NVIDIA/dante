---
name: launchlayer
description: Answer questions about NVIDIA DSX LaunchLayer (Launch Layer), its documented integrations, and its relationship to NICo and VMaaS. Use for LaunchLayer architecture, workflow, REST API, OpenAPI schema, and live service inspection questions.
---

<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# LaunchLayer

## First action

Resolve `PLUGIN_ROOT` as the directory two levels above this `SKILL.md`; use
absolute paths derived from the installed skill, not the working directory.
The following commands are agent actions; show commands to the user only when requested.
Use the selected saved connection name for `NAME`. If none is selected, resolve the
saved default or sole connection; omit `--connection NAME` only for that resolution.

For “show current LaunchLayer requests”, start with:

```sh
python3 "$PLUGIN_ROOT/scripts/nico_read.py" --connection NAME list sites
python3 "$PLUGIN_ROOT/scripts/launchlayer_read.py" --connection NAME --service compute-api --path /v1/requests --all --summary
```

Use the selected NICo site's detail when a site is already resolved. The service
reader supplies organization scope from its saved service profile. For another
operation, use `--service SERVICE --list-paths` and the relevant API reference to
select a supported path; never derive it from the product name.

For every connected question, **run `scripts/nico_read.py` against the selected
operational NICo deployment in this turn and include a verified nico-ui link**.
Read the relevant NICo Site/dependencies for context, then use `launchlayer_read.py`
for LaunchLayer state. Follow the shared [live inspection contract](../nico/references/response-presentation.md#complete-requested-live-inspection)
even for how-to and conceptual questions. Documentation alone is incomplete.

Handle questions about LaunchLayer in the NVIDIA DSX context. Distinguish this
product from unrelated web-app builders and Steam launchers with the same name.
For REST API questions, read the [service API guide](references/api.md) and only
the relevant bundled OpenAPI schema. The bundle contains observed deployment
contracts and source snapshots; the public references below provide integration
context. They are different kinds of evidence.

Read the shared [response guidance](../nico/references/response-presentation.md).
Lead with the requested workflow, use live examples when relevant, and explain
material limits in concrete terms. Source tables below guide research; they are
not an answer template or a list of disclaimers to repeat.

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
  [NICo](../nico/SKILL.md), or [VMaaS](../vmaas/SKILL.md), using verified product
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
