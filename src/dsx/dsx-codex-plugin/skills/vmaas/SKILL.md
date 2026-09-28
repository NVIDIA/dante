---
name: vmaas
description: Answer NVIDIA DSX VMaaS (Virtual Machine as a Service) questions about VM lifecycle, virtualization, networking, readiness, REST APIs, OpenAPI schemas, and live service inspection. Use for DSX VM service guidance; distinguish this from Red Hat Vulnerability Metadata as a Service.
---

<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# VMaaS

Answer VMaaS questions in the NVIDIA DSX context. For exact REST APIs, read the
[VM API guide](references/api.md) and its bundled OpenAPI schemas. For conceptual
questions, use the public architecture and validation references below. Those
public references describe requirements, not the deployment's REST contract.
Do not substitute the unrelated RedHatInsights/vmaas vulnerability service.

## Public documentation and API coverage

| Source | Use and limit |
| --- | --- |
| [NVIDIA DSX documentation](https://docs.nvidia.com/dsx/) | Current documentation catalog and reference architectures |
| [IaaS architecture and compute management](https://docs.nvidia.com/dsx/ncp/part-1-software-reference-guide/infrastructure-as-a-service) | VM lifecycle and relationships among the cloud control plane, compute, SDN, storage, and IAM |
| [Performance requirements](https://docs.nvidia.com/dsx/ncp/part-1-software-reference-guide/performance-requirements) | VM networking, GPU topology, and isolation considerations |
| [NICo's place in the stack](https://docs.nvidia.com/infra-controller/documentation/overview/what-is-nico) | Bare-metal infrastructure consumed by higher-level VM services |
| [NVIDIA AI Cloud Validation](https://github.com/NVIDIA/ai-cloud-validation) | Validation tooling; not a VM provisioning API |
| [Validation requirements matrix](https://github.com/NVIDIA/ai-cloud-validation/blob/main/docs/requirements/test-requirements-matrix.adoc) | VMaaS requirements and test coverage; requirements do not prove a deployment supports a feature |

Source review: 2026-09-28. No dedicated public NVIDIA DSX VMaaS product guide or
REST/OpenAPI schema was found in NVIDIA or dsx-ai-factory GitHub repositories or
NVIDIA documentation. The linked public architecture and validation material
supports conceptual answers. A NICo OpenAPI schema defines NICo operations, not
the VMaaS service API; neither that schema nor Red Hat's VMaaS API is a substitute.
The bundled [VM API schemas](references/api.md#schemas-and-operations) fill part
of that gap with a live compute-provisioning contract and a source VM-image contract.

## Explain and diagnose

- For a conceptual question, fetch the relevant public guide and explain the
  requested workflow without requiring a live connection. For implementation
  details, identify the actual VM platform and release from supplied context;
  do not assume every DSX deployment uses the same hypervisor or API.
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
  label source-only contracts when their runtime match is unverified.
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
  VPCs. Reuse the shared provisioning endpoint. Report missing services and failed
  reads explicitly. Questions and diagnostics do not authorize VM creation,
  deletion, migration, or power changes.

Cite the specific guide or schema used, distinguish requirements from
observed behavior, and show commands only when requested. Revisit the dated source
gap when newer public documentation becomes available or the user supplies it.
