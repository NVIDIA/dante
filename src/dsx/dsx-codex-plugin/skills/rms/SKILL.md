---
name: rms
description: Answer questions about NVIDIA Rack Management Service (RMS), including rack power, firmware, inventory, switch operations, configuration, and its documented API contracts. Use for DSX RMS documentation and troubleshooting; NICo provisioning belongs to the nico skills.
---

<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# RMS

## First action

Resolve `PLUGIN_ROOT` as the directory two levels above this `SKILL.md`; use
absolute paths derived from the installed skill, not the working directory.
The following commands are agent actions; show commands to the user only when requested.
Use the selected saved connection name for `NAME`. If none is selected, resolve the
saved default or sole connection; omit `--connection NAME` only for that resolution.

For a connected rack question, begin with NICo site context:

```sh
python3 "$PLUGIN_ROOT/scripts/nico_read.py" --connection NAME list sites
```

Use the selected site's detail when already resolved. Then read the relevant RMS
guide below (firmware questions use `references/firmware.md`). There is no bundled
RMS live reader; report that coverage limit and use only a separately verified RMS
interface. Do not invent an RMS MCP server or translate protobuf RPCs to REST URLs.

For every connected question, **run `scripts/nico_read.py` against the selected
operational NICo deployment in this turn and include a verified nico-ui link**.
Read the relevant NICo Site/dependencies for context; use a separately available
verified RMS REST endpoint for RMS state, if one exists. This plugin bundles no RMS
reader; otherwise report live RMS state as unavailable. Follow the shared
[live inspection contract](../nico/references/response-presentation.md#complete-requested-live-inspection)
even for how-to and conceptual questions. Documentation alone is incomplete.

Explain NVIDIA Rack Management Service using the public documentation and API
contracts below. Fetch the relevant page or schema before giving version-sensitive
details. Match the deployed release when known; GitHub `main` describes current
development and may differ from a running server.

Read the shared [response guidance](../nico/references/response-presentation.md).
Lead with the requested workflow, use live examples when relevant, and explain
material limits in concrete terms. Source tables below guide research; they are
not an answer template or a list of disclaimers to repeat.

For firmware questions, read [firmware maintenance](references/firmware.md).
It supplies the inventory → compatible artifacts → update jobs → verification
workflow even when web access is unavailable. A general how-to need not inspect
unrelated NICo inventory or establish a live RMS session before explaining it.

## Documentation and API sources

| Source | Use |
| --- | --- |
| [Public RMS documentation](https://docs.nvidia.com/rms/) | Documentation entry point and topic navigation |
| [Overview](https://docs.nvidia.com/rms/documentation/overview/) | Scope, hardware operations, and relationship to higher control planes |
| [Operations](https://docs.nvidia.com/rms/documentation/operations/overview/) | RPC conventions, failures, and asynchronous jobs |
| [Configuration](https://docs.nvidia.com/rms/documentation/configuration/configuring-rms/) | Server settings and TLS configuration |
| [RMS source](https://github.com/dsx-ai-factory/nv-rms) | Release-specific behavior, deployment charts, and dependency versions |
| [Client and wire types](https://github.com/dsx-ai-factory/nv-rms-client) | Shared protobuf contracts and Rust client |
| [RackManager protobuf schema](https://github.com/dsx-ai-factory/nv-rms-client/blob/main/proto/rack_manager.proto) ([raw](https://raw.githubusercontent.com/dsx-ai-factory/nv-rms-client/main/proto/rack_manager.proto)) | RPC names, request/response messages, and enums |
| [RackManagerV2 protobuf schema](https://github.com/dsx-ai-factory/nv-rms-client/blob/main/proto/rack_manager_v2.proto) ([raw](https://raw.githubusercontent.com/dsx-ai-factory/nv-rms-client/main/proto/rack_manager_v2.proto)) | V2 fabric configuration contract; verify server support before use |

Source review: 2026-09-28. No public RMS REST/OpenAPI
schema was found in the server or client repositories. Redfish and NVUE REST are
interfaces RMS uses to reach hardware; their schemas do not define an RMS REST
API. Use the protobuf definitions for documentation research only. All live service
queries must use verified REST endpoints; do not translate RPC names into HTTP paths. For an exact server release, resolve its `librms`
dependency revision before choosing a client schema.

## Answer and investigate

- RMS owns rack hardware operations. An external system supplies authoritative
  targets; distinguish registered nodes from caller-supplied ephemeral batch
  targets. Route bare-metal provisioning and tenant networking to
  [NICo](../nico/SKILL.md), and VM service questions to [VMaaS](../vmaas/SKILL.md).
- For API questions, inspect the relevant RPC and its referenced messages,
  including enum values, authentication, and response semantics. Preserve mTLS
  prerequisites; do not suggest disabling authentication as a troubleshooting step.
- A successful transport response can carry a business `Failure`. Check that status and
  per-node results. A returned job ID means work was accepted: inspect parent and
  child job outcomes before reporting completion or retrying a partial batch.
- For troubleshooting, separate evidence about the RMS service, hardware
  reachability, device state, and job state. Job tracking is in memory; after a
  restart or retention expiry, an absent job does not prove that no hardware
  change happened.
- These skills add documentation guidance, not an RMS connection or client tool.
  Use only an available, verified REST endpoint for authorized live inspection and
  state any access gap. A NICo saved connection does not establish RMS access. Teaching
  or investigating a workflow does not authorize power, firmware, or switch changes.

Explain the result in prose, cite the specific public guide/schema used, and
provide commands only when requested. Use prospective language for the procedure and identify actual live examples
naturally. State a missing live interface once when relevant to the requested work.
