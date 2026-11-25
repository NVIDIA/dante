<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# populate-mock-aifactory-data

Populates a deterministic, internally related large-AI-factory dataset across
the PostgreSQL databases owned by the integrated NICo stack. One task seeds:

- `nico_rest`: an existing live anchor site, provider and tenant visibility,
  tenant accounts (including the UI tenant's provider account), allocations and
  instance-type constraints, VPCs, subnets, instance types, deterministic
  machine-to-instance-type associations, machines, instances, an OS image, SSH
  access data, and audit history.
- `nico_system_nico`: Core tenants, instance types, a fixture-owned machine SKU,
  actual and expected racks, machines, switches, and power shelves, machine
  discovery topologies, VPCs, instances, completed validation, structured
  machine health, and per-device BMC credential-rotation status.
- `flow`: NVLink domains, racks, compute, switch, and power-shelf components,
  synthetic BMC endpoints, terminal task history, operation rules/runs, and a
  disabled task schedule.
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
Generated NICo MicroK8s demo workspaces therefore set
`require_all_databases: false`: compatible databases that exist are populated,
while absent PSM or NSM PostgreSQL databases are reported as skipped. Use
`require_all_databases: true` only when the deployment explicitly provisions
all five PostgreSQL stores.

The REST fixture reuses one live, Flow-enabled site. It prefers an unclaimed
site already in `organization`, records that site's original organization and
provider, and temporarily routes it to the requested organization when
necessary. Cleanup restores those fields exactly. A scenario already attached
with a different organization or seed is rejected instead of adopting its
records; a site without Flow enabled is never selected because rack and task
APIs require that capability.

Use this task only in an isolated demo environment. Direct database insertion
bypasses normal NICo API validation and reconciliation. `confirm` therefore
defaults to `false`, and the task refuses to run until it is explicitly set to
`true`.

The Core `expected_*` rows use the same rack IDs and BMC MAC identities as the
Flow rows. This is required because Flow's periodic expected-inventory mirror
treats Core as authoritative and soft-deletes racks or components that Core no
longer reports. Core instance-type associations and REST allocation constraints
likewise keep site-worker reconciliation and `allocationStats` internally
consistent. The Core SKU and topology rows preserve the machine device type,
architecture, vendor, product, and serial fields when site-worker refreshes the
REST projection.

## Parameters

| Parameter | Type | Default | Required | Description |
|---|---|---:|:---:|---|
| `skip` | boolean | `false` | No | Skip the task. |
| `confirm` | boolean | `false` | Yes | Acknowledge that the target is an isolated demo environment that may be modified. |
| `require_all_databases` | boolean | `true` | No | Fail if any of the five NICo domain databases is absent. |
| `scenario` | string | `large-ai-factory` | No | Lowercase single-segment label used in names and metadata. |
| `organization` | string | `test-org` | No | Lowercase NICo organization that owns and can list the site-scoped REST fixtures. |
| `seed` | integer | `20260812` | No | Stable seed used to derive deterministic UUIDs. |
| `sites` | integer | `2` | No | Number of logical site partitions used to size Core/Flow data and resource names; REST rows use the live anchor site. |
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
| `scenario`, `organization`, `seed` | Identity and REST visibility scope of the generated deterministic dataset. |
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
    organization: test-org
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

The same scenario, organization, seed, and scale controls produce the same
primary identifiers. Inserts use conflict handling, so repeated requests repair
fixture-owned records and do not create duplicates. Ownership checks reject
deterministic ID collisions rather than adopting unrelated machines, racks,
tenants, providers, users, or site routes. The task is additive and does not
remove unrelated data.
To customize individual records beyond the scale controls, edit the focused SQL
fixture builders in `src/dante/pkg/dsx/nico/mock_aifactory.go` and update their
tests.

The row count in the result is the deterministic intended fixture count, not a
claim that every insert was new on an idempotent rerun. When
`require_all_databases` is true, all required tables and columns are checked
after optional PSM/NSM migration and before the first fixture transaction. A
missing or incompatible schema therefore cannot leave only the earlier domain
databases populated. With the option false, an absent or incompatible domain
database is reported as skipped.

For the documented defaults, this yields the requested `13` visible tenant
accounts and `24` allocations. Intended row counts are `1107` for `nico_rest`,
`2216` for `nico_system_nico`, `1055` for `flow`, `128` for `psm`, and `64` for
`nsm`. The formulas are:

- REST: `16 + sites + 2*tenants + vpcs + subnets + 2*allocations + 2*machines + instances`
- Core: `1 + sites + tenants + 2*racks + 6*machines + instances + vpcs + 2*racks*(switches_per_rack + power_shelves_per_rack)`
- Flow: `sites + racks + 2*(machines + racks*(switches_per_rack + power_shelves_per_rack)) + tasks + racks + 3`
- PSM: `2*racks*power_shelves_per_rack`
- NSM: `2*racks*switches_per_rack`
