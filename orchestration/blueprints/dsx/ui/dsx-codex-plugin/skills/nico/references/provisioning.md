<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Allocations, networking, and instance provisioning

Sources: [REST getting started](https://docs.nvidia.com/infra-controller/rest-api-reference/getting-started),
[resource overview](https://docs.nvidia.com/infra-controller/rest-api-reference/resource-overview),
and [REST OpenAPI schema](https://github.com/dsx-ai-factory/infra-controller/blob/main/rest-api/openapi/spec.yaml).
See [source/version notes](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico/references/api.md).

## Plan before creating resources

Resolve the organization mode, site, intended compute, networking type, OS boot
configuration, existing resource IDs, and any missing dependencies. Reuse suitable
resources. An allocation creates the tenant in Core; a network allocation derives
a tenant IP Block. A provider-owned Site IP Block and the derived tenant block are
not interchangeable inputs.

- Provider flow: establish the Tenant Account and its acceptance, associate
  machines with an Instance Type, then grant compute and network allocations.
- Tenant flow: accept the Tenant Account, discover allocated sites/resources,
  create or reuse networking and OS, then request an instance by Instance Type.
- Service-account flow: initialize the service account, which represents provider
  and tenant in the same organization. Targeted machine selection depends on
  effective site capabilities; do not infer it solely from the role name.

Current provider/tenant retrieval endpoints initialize identities. Account setup
is not necessarily observational even when implemented with GET.

## Version-sensitive Site IP Blocks

The public getting-started page instructs providers to create overlay IP Blocks.
Some deployed releases instead inventory Site IP Blocks automatically from fabric
prefixes. On those releases, wait for that inventory rather than create provider
blocks. Determine the deployed release and actual
inventory before choosing either behavior. Do not create duplicates to resolve a
missing inventory response.

On deployments that inventory fabric prefixes automatically, an older root block
can remain Ready after the site's fabric configuration changes. Before selecting
an existing block for FNN, compare its exact CIDR, site and provider/root ownership
with the selected site's active Core fabric prefixes and intended tenant network.
Use deployment-matched runtime inventory or, when available and authorized, the
configuration actually loaded by Core; an image default, unused configuration file,
resource name or Ready status does not establish that match. If the active prefixes
cannot be verified, retain the candidates and state the unresolved compatibility
check before dependent network allocation. Do not delete, rewrite or duplicate
blocks to resolve the discrepancy. This check concerns auto-inventoried fabric
blocks; releases supporting manually configured overlays still use their documented
overlay contract and do not acquire an automatic-fabric-only restriction.

## Network dependencies

Wait for the VPC to reach `Ready`, then use its actual `networkVirtualizationType`:

| VPC type | Instance networking preparation |
| --- | --- |
| `FNN` | Create/reuse a VPC Prefix using the tenant IP Block; reference it in interfaces |
| `ETHERNET_VIRTUALIZER` | Create/reuse an IPv4 Subnet from a Ready tenant-allocated IPv4 block at the same site; reference it in interfaces |
| `FLAT` | No VPC Prefix/Subnet; set `autoNetwork: true` and omit `interfaces` |

Confirm all body fields against the deployed schema. Use the requested OS/image
and boot configuration; do not adopt public sample userdata or passwords.

## Execute and resume through REST

Use the [REST workflow helper](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico-onboarding/references/execution.md) to
record concrete actions, accepted IDs, readiness checks, and unresolved work.
Reuse exact resources and check drift before advancing. Separate provider/tenant
organizations require credentials authorized for the selected operation.

After authorized changes, inspect actual resource status with bounded polling.
Record created IDs and unresolved dependencies. A timeout leaves the result pending;
check existing resources before retrying an ambiguous create. Cleanup of partial
work must respect the user's scope and shared-resource dependencies.
