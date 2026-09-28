---
name: vmaas
description: Answer NVIDIA DSX VMaaS (Virtual Machine as a Service) questions about VM lifecycle, virtualization, networking, readiness, and API documentation. Use for DSX VM service guidance; distinguish this from Red Hat Vulnerability Metadata as a Service.
---

<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# VMaaS

Answer VMaaS questions in the NVIDIA DSX context. Start with the public NVIDIA
architecture and validation references below. They describe requirements and
integration responsibilities, not a specific VMaaS implementation's REST contract.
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
- Before supplying an exact REST request, locate a release-matched public schema
  or use the user's product documentation/schema. Resolve paths, referenced
  models, authentication, tenancy, asynchronous status, and pagination from it.
  State any missing contract and give the supported conceptual answer; do not
  guess URLs, payloads, state names, or a default `/openapi.json` endpoint.
- These skills do not add a VMaaS client or saved connection type. Use an existing
  verified interface for authorized live reads, and state any coverage gap. Keep
  VMaaS credentials separate from NICo credentials. Questions and diagnostics do
  not authorize VM creation, deletion, migration, or power changes.

Cite the specific public guide or schema used, distinguish requirements from
observed behavior, and show commands only when requested. Revisit the dated source
gap when newer public documentation becomes available or the user supplies it.
