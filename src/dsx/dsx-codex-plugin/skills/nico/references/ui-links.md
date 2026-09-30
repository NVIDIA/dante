<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# NICo UI links

Use the selected connection's verified `presentation.ui_base_url` or a user-verified UI base. Never infer it from an API port. If unavailable, report the missing UI link and continue API inspection. A UI shell does not establish browser authentication.

Append `#<perspective>/<page>/<kind>/<encoded-id>?site=<encoded-site-id>`. Use current record IDs and actual site; for Sites, both IDs are the Site ID. Encode each raw component once with `urllib.parse.quote(value, safe="")`. Omit site only for unscoped objects; unresolved scope needs a labeled page fallback. Links do not prove readiness.

Put relevant object links and official documentation in the final **Resources** list. Choose provider/tenant/read-only perspective for the user's role. Supported routes:

| Object | Fragment prefix | Identity or onboarding context |
| --- | --- | --- |
| Site | `#provider/sites/site` | Site record ID; Step 1 |
| Machine | `#provider/machines/machine` | API Machine ID; Steps 4 and 7 |
| Tenant Account | `#provider/tenants/tenant` | Tenant Account record ID; Step 5 |
| Instance Type | `#provider/tenants/instanceType` | Instance Type ID; Steps 6 and 7 |
| Allocation | `#provider/tenants/allocation` | Allocation ID; Steps 8 and 9 |
| Instance | `#tenant/instances/instance` | Instance ID; Step 13 |
| VPC | `#tenant/network/vpc` | VPC ID; Step 10 |
| Subnet | `#tenant/network/subnet` | Subnet ID; Step 11 |
| VPC Prefix | `#tenant/network/vpcPrefix` | VPC Prefix ID; Step 11 |
| InfiniBand partition | `#tenant/network/infinibandPartition` | Partition ID; optional before Step 10 |
| NVLink logical partition | `#tenant/network/nvLinkLogicalPartition` | Partition ID; optional before Step 10 |
| Operating System | `#tenant/configuration/os` | OS ID; Step 12 |
| SSH key group | `#tenant/configuration/ssh` | SSH key group ID |
| Credential record | `#provider/configuration/credential` | Nonsecret credential record ID |
| Rack overview | `#provider/racks/rack` | Rack record ID |
| Task run overview | `#provider/operations/task` | Task Run ID |
| Repair | `#provider/operations/repair` | Repair record ID |
| Kubernetes component | `#provider/platform/component` | UI component record ID |
| Expected Machine | `#provider/hardware/expectedMachines` | Expected Machine record ID; Step 3 |
| Expected rack | `#provider/hardware/expectedRacks` | Expected rack record ID |
| Expected switch | `#provider/hardware/expectedSwitches` | Expected switch record ID |
| Expected power shelf | `#provider/hardware/expectedPowerShelves` | Expected power shelf record ID |
| Observed hardware rack | `#provider/hardware/racks` | Returned rack ID, possibly `A/12` |
| Observed hardware tray | `#provider/hardware/trays` | Returned tray ID |
| Hardware task | `#provider/hardware/tasks` | Hardware Task ID |
| Hardware task rule | `#provider/hardware/taskRules` | Task Rule ID |
| Hardware task run | `#provider/hardware/taskRuns` | Task Run ID |

Tenant Account links use `account.id`, not `tenantId`. Machine links use
`machine.id`, not its displayed `controllerMachineId`. Expected Machine links
use the expected record's `id`, not the discovered `machineId`; link both when
explaining discovery. Expected racks have a record `id` distinct from `rackId`.
OS records may carry `siteIds` or `siteAssociations`; use the relevant member site.
Observed hardware requires provider access; tenant access to expected equipment
depends on site permissions. Hardware `tasks` uses Task IDs; `operations/task`
and hardware `taskRuns` use Task Run IDs. Choose from the actual API resource.

## Unsupported objects

IP Blocks use the labeled `#provider/onboarding?site=<site-id>` page and related Allocation. Machine associations link the Machine and Instance Type. For other unsupported objects use a labeled scoped page; never invent IDs/routes. Saved connections and CLI profiles are local configuration, not NICo objects.

Routes were verified against Dante nico-ui on 2026-09-17; check the deployed router if a route fails or its version changes.
