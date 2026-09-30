<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Tenant setup and inventory

A Tenant is an organization’s NICo identity. A Tenant Account is its relationship with one provider. The sequence is: prepare IdP membership/login → initialize the Tenant **as that tenant** → provider creates an Invited Tenant Account → tenant accepts → verify that account is Ready → provider allocates compute/network capacity. Enabling an OAuth service account is an authentication prerequisite, not invitation acceptance. Provider credentials do not automatically authenticate as a new tenant. IdP preparation belongs to that identity system. Creating roles, invitations or allocations requires authorization.

For tenant/account/site questions, use [live reading](reading.md) to collect `tenant/account`, `allocation` and `site` with `--all`. Tenant Accounts are organization-scoped; apply site filters only where supported. Join allocations to actual tenant identity and resolve site IDs. Start from all accounts, including Invited accounts and those with no allocations. Claim absence only after complete collection, within the current credentials’ visibility. Link accounts by `account.id`, not `tenantId`. Show a compact table plus a short creation explanation and Resources.

For network partitioning, inspect IP Blocks, allocations and VPCs as requested; resolve tenant and site ownership before grouping. Network allocation derives tenant address space; VPC/subnet or prefix creation consumes it. Compute grants are separate. Interpret each allocation constraint by its type: IP `PrefixLength: 26` means a `/26` allocation, not 26 addresses; instance `Count` is a quantity.

For writes, inspect the complete provider/tenant pair first: absent permits invitation, Invited requires acceptance, Ready permits reuse. Other states or incomplete inventory need diagnosis. `tenant current`, `infrastructure-provider current` and `service-account current` can initialize entities despite GET. They are excluded from ordinary reads. Read [identity and execution](tenant-execution.md) only for setup, exact command authoring, or authorized writes.

## Documentation

- [Tenant management](https://docs.nvidia.com/infra-controller/documentation/configuration-day-1/tenant-management)
- [Identity prerequisites](https://docs.nvidia.com/infra-controller/documentation/configuration-day-1/tenant-management-with-keycloak)
- [Create Tenant Account](https://docs.nvidia.com/infra-controller/rest-api-reference/api-reference/tenant-account/create-tenant-account)
- [Accept Tenant Account](https://docs.nvidia.com/infra-controller/rest-api-reference/api-reference/tenant-account/update-tenant-account)

Match exact payloads to the deployment contract; the detailed execution reference records acceptance-version evidence.
