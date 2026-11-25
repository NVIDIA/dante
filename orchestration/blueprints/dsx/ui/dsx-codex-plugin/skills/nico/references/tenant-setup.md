<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Tenant setup

NICo has one Tenant per organization. A Tenant Account represents that tenant's
relationship with a provider; it does not limit the tenant to one provider.

For an ordinary explanation, the workflow is:

1. Prepare provider access and the tenant's IdP membership/login.
2. Initialize the provider and tenant identities if needed, using their respective credentials.
3. Provider invites the tenant organization; tenant accepts the invitation.
4. Verify that the Tenant Account is Ready.
5. Grant compute and network allocations separately, per site.

The saved agent credential does not establish the new tenant's identity. Teaching
this flow does not authorize initialization, invitation, acceptance or allocations.

For current accounts and allocated sites, use
`nico_read.py --connection NAME inspect tenants`. It joins by actual tenantId,
keeps accounts without allocations, and reports coverage. Account ID and tenant ID
are different identities. Absence of allocations requires complete allocation
coverage. No metadata/authentication preflight is needed for this explanation.

Keep the explanation in product terms; endpoint paths and payloads belong only
in explicitly requested API commands. For those, authorized execution, or an actual
identity/invitation failure, read [identity setup and REST operations](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico/references/tenant-identity-and-api.md).

Sources: [tenant management](https://docs.nvidia.com/infra-controller/documentation/configuration-day-1/tenant-management),
[Keycloak prerequisites](https://docs.nvidia.com/infra-controller/documentation/configuration-day-1/tenant-management-with-keycloak).
