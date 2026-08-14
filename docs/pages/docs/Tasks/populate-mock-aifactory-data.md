<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# populate-mock-aifactory-data

Populates a deterministic, internally related large-AI-factory dataset across
the PostgreSQL databases owned by the integrated NICo stack. One task seeds:

- `nico_rest`: provider, sites, tenants, tenant accounts, allocations, VPCs,
  subnets, instance types, machines, and instances.
- `nico_system_nico`: Core tenants, racks, machines, VPCs, instances, and
  completed validation history.
- `flow`: NVLink domains, racks, compute and switch components, synthetic BMC
  endpoints, terminal task history, operation rules/runs, and a disabled task
  schedule.
- `psm`: power-management controllers and completed firmware history.
- `nsm`: NVSwitch inventory and completed firmware history.

The task deliberately does not write to PostgreSQL's administrative database,
Keycloak's identity store, or Temporal's persistence databases. Those databases
contain platform state rather than NICo API fixtures.

If the `psm` or `nsm` database exists but has not been initialized, the task
runs that deployed component's own migration binary before inserting fixtures.
The reference NICo Flow chart currently starts PSM and NSM with their default
in-memory stores, so PostgreSQL fixtures in those two databases are available
for database-oriented demos but are not reflected by those running gRPC
services unless the deployment is separately configured for PostgreSQL.

Use this task only in an isolated demo environment. Direct database insertion
bypasses normal NICo API validation and reconciliation. `confirm` therefore
defaults to `false`, and the task refuses to run until it is explicitly set to
`true`.

## Parameters

| Parameter | Type | Default | Required | Description |
|---|---|---:|:---:|---|
| `skip` | boolean | `false` | No | Skip the task. |
| `confirm` | boolean | `false` | Yes | Acknowledge that the target is an isolated demo environment that may be modified. |
| `require_all_databases` | boolean | `true` | No | Fail if any of the five NICo domain databases is absent. |
| `scenario` | string | `large-ai-factory` | No | Lowercase single-segment label used in names and metadata. |
| `seed` | integer | `20260812` | No | Stable seed used to derive deterministic UUIDs. |
| `sites` | integer | `2` | No | Number of sites. |
| `tenants` | integer | `12` | No | Number of tenant organizations. |
| `racks_per_site` | integer | `8` | No | Number of GB200-class racks per site. |
| `compute_trays_per_rack` | integer | `18` | No | Number of compute trays per rack. |
| `switches_per_rack` | integer | `2` | No | Number of NVSwitch trays per rack. |
| `power_shelves_per_rack` | integer | `4` | No | Number of power shelves per rack. |
| `vpcs_per_tenant_per_site` | integer | `2` | No | Number of VPCs per tenant/site pair. |
| `subnets_per_vpc` | integer | `4` | No | Number of IPv4 workload subnets per VPC. |
| `machine_utilization_percent` | integer | `70` | No | Percentage of machines assigned a ready instance. |
| `historical_tasks` | integer | `250` | No | Number of completed or failed Flow task records. |

## Results

| Field | Description |
|---|---|
| `scenario`, `seed` | Identity of the generated deterministic dataset. |
| `databases` | Per-database status, estimated inserted row count, and skip reason. |
| `sites`, `tenants`, `racks` | Generated infrastructure hierarchy counts. |
| `machines`, `instances` | Generated compute inventory and assigned workload counts. |
| `vpcs`, `subnets`, `allocations` | Generated tenant networking and capacity counts. |
| `tasks` | Generated terminal Flow task count. |

## Example

Run this only after NICo prerequisites, Core, REST, Flow, PSM, and NSM have
finished their database migrations:

```yaml
tasks:
  populate-mock-aifactory-data:
    confirm: true
    scenario: large-ai-factory
    seed: 20260812
    sites: 2
    tenants: 12
    racks_per_site: 8
    compute_trays_per_rack: 18
    switches_per_rack: 2
    power_shelves_per_rack: 4
    vpcs_per_tenant_per_site: 2
    subnets_per_vpc: 4
    machine_utilization_percent: 70
    historical_tasks: 250

workflows:
  populate-mock-aifactory-data:
    - populate-mock-aifactory-data
```

The same scenario and seed produce the same primary identifiers. Inserts use
conflict handling, so repeated requests are stable and do not create duplicate
primary-key records. The task is additive and does not remove unrelated data.
To customize individual records beyond the scale controls, edit the focused SQL
fixture builders in `src/dante/pkg/dsx/nico/mock_aifactory.go` and update their
tests.

The row count in the result is the deterministic intended fixture count, not a
claim that every insert was new on an idempotent rerun. Schema compatibility is
checked by PostgreSQL: a missing or incompatible required table causes that
database transaction, and therefore the task, to fail.
