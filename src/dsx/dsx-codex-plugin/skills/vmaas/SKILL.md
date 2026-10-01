---
name: vmaas
description: Answer NVIDIA DSX VMaaS (Virtual Machine as a Service) questions about VM lifecycle, virtualization, networking, readiness, REST APIs, OpenAPI schemas, and live service inspection. Use for DSX VM service guidance; distinguish this from Red Hat Vulnerability Metadata as a Service.
---

<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# VMaaS

## First action

Resolve `PLUGIN_ROOT` as the directory two levels above this `SKILL.md`; use
absolute paths derived from the installed skill, not the working directory.
The following commands are agent actions; show commands to the user only when requested.
Use the selected saved connection name for `NAME`. If none is selected, resolve the
saved default or sole connection; omit `--connection NAME` only for that resolution.

For “show virtual instances”, start with:

```sh
python3 "$PLUGIN_ROOT/scripts/nico_read.py" --connection NAME list sites
python3 "$PLUGIN_ROOT/scripts/vmaas_read.py" --connection NAME --service compute-provisioning --path /v1/virtual-instances --all --summary
```

Use the selected NICo site's detail when a site is already resolved. Read relevant
VM images with `--service vm-images --path /v1/vm-images --all --summary` and
LaunchLayer requests with its reader when required by the question. Keep these
service scopes separate from the NICo site. Missing service configuration is an
access limit; never guess its URL or substitute NICo instances for VMs.

For every connected question, **run `scripts/nico_read.py` against the selected
operational NICo deployment in this turn and include a verified nico-ui link**.
Read the relevant NICo Site/dependencies for context, then use `vmaas_read.py` and
`launchlayer_read.py` for VM service state. Follow the shared
[live inspection contract](../nico/references/response-presentation.md#complete-requested-live-inspection)
even for how-to and conceptual questions. Documentation alone is incomplete.

Answer VMaaS questions in the NVIDIA DSX context. For exact REST APIs, read the
[VM API guide](references/api.md) and its bundled OpenAPI schemas. For conceptual
questions, use the public architecture and validation references below. Those
public references describe requirements, not the deployment's REST contract.
Do not substitute the unrelated RedHatInsights/vmaas vulnerability service.

Read the shared [response guidance](../nico/references/response-presentation.md).
Lead with the requested workflow, use live examples when relevant, and explain
material limits in concrete terms. Source tables below guide research; they are
not an answer template or a list of disclaimers to repeat.

## Public documentation and API coverage

| Source | Use and limit |
| --- | --- |
| [NVIDIA DSX documentation](https://docs.nvidia.com/dsx/) | Current documentation catalog and reference architectures |
| [IaaS architecture and compute management](https://docs.nvidia.com/dsx/ncp/part-1-software-reference-guide/infrastructure-as-a-service) | VM lifecycle and relationships among the cloud control plane, compute, SDN, storage, and IAM |
| [Performance requirements](https://docs.nvidia.com/dsx/ncp/part-1-software-reference-guide/performance-requirements) | VM networking, GPU topology, and isolation considerations |
| [NICo's place in the stack](https://docs.nvidia.com/infra-controller/documentation/overview/what-is-nico) | Bare-metal infrastructure consumed by higher-level VM services |
| [NVIDIA AI Cloud Validation](https://github.com/NVIDIA/ai-cloud-validation) | Validation tooling; not a VM provisioning API |
| [Validation requirements matrix](https://github.com/NVIDIA/ai-cloud-validation/blob/main/docs/requirements/test-requirements-matrix.adoc) | VMaaS requirements and test coverage; requirements do not prove a deployment supports a feature |

The bundled API guide records schema origins and version limits. Use it for
contract details; the public sources provide architectural context. Teach
capabilities supported by those contracts without leading with the history of
public-documentation searches. Review newer sources when the question needs them.

## Explain and diagnose

- For a conceptual question, fetch the relevant public guide and explain the
  requested workflow without requiring a live connection. For implementation
  details, identify the actual VM platform and release from supplied context;
  do not assume every DSX deployment uses the same hypervisor or API.
- When teaching a LaunchLayer VM launch, include tenant enablement and sufficient
  instance grants alongside the usable VM type/profile, image, and virtualized
  VPC. Consult the Tenant Management schema for the allowance semantics. An
  authorized login and available host capacity do not themselves grant a tenant
  permission to consume that capacity.
- Separate the requested VM's state from its host, image, placement/capacity,
  GPU assignment, network attachment, storage, and guest boot evidence. Use the
  platform's verified relationships and states; a ready bare-metal host or an
  accepted create request does not prove a running, reachable guest.
- Use [NICo](../nico/SKILL.md) for physical-host provisioning and its network
  resources, [RMS](../rms/SKILL.md) for rack hardware operations, and
  [LaunchLayer](../launchlayer/SKILL.md) for questions about that product. Explain
  ownership without turning the VM request into a NICo bare-metal launch.
- For exact REST guidance, use the VM API guide to select the shared
  compute-provisioning or VM-image schema. Resolve paths, referenced models,
  authentication, tenancy, asynchronous status, and pagination from that schema.
  Prefer the selected deployment's served contract over a bundled snapshot and
  explain version differences that affect the requested operation.
- A served schema or a successful virtual-instance list does not prove VM
  provisioning works. Check the virtual-instance controller, VM image service and
  controller, and the selected tenant-cluster virtualization dependencies before
  claiming readiness; inspect current resources rather than reusing snapshot health.
- When asked for schemas, provide the actual YAML file links plus any verified
  serving URLs. Separate VMaaS and Launch Layer tables when both are requested;
  identify that compute-provisioning also exposes bare-metal operations.
- For live reads, follow [service read access](../../docs/service-read-access.md).
  Resolve saved services and use `scripts/vmaas_read.py` for virtual instances and
  VM images; use `scripts/launchlayer_read.py` for compute requests, settings, and
  VPCs. Reuse the shared provisioning endpoint. State failed reads that limit the
  requested answer once, with their practical consequence; do not inventory unrelated
  services. Questions and diagnostics do not authorize VM creation,
  deletion, migration, or power changes.

Cite the specific guide or schema used, distinguish requirements from
observed behavior, and show commands only when requested. Use newer product
documentation when available or supplied by the user.
