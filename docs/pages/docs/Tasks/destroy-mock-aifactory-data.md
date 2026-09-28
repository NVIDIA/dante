# destroy-mock-aifactory-data

Removes the deterministic rows created by `populate-mock-aifactory-data` from
the five NICo-owned PostgreSQL databases. The task leaves unrelated application
and platform data untouched and safely reports absent databases as skipped by
default, which makes it suitable for interrupted destroy lifecycles.

Cleanup uses exact scenario/organization/seed identities and child-first
deletion. It restores the reused REST site's original organization and provider
instead of deleting the site. Optional PSM/NSM firmware-history tables may be
absent; their owned controller/switch rows are still removed, and repeated
cleanup remains a no-op. A live marker for the same scenario with a different
organization or seed is rejected.

Database cleanup removes Core's authoritative expected and runtime inventory
first, then Flow inventory, and restores the REST site route last. This order
prevents either reconciliation worker from republishing fixture rows after their
downstream projection has already been cleaned.

Cleanup also removes the fixture's exact UI tenant account and REST allocation
constraints. REST machine-to-instance-type associations, capabilities, and
machine/instance interfaces are removed child-first, including NVLink,
InfiniBand, SSH-group, and DPU-extension instance associations. An unrelated
expected-machine record is disassociated rather than deleted, and an unrelated
machine or instance referencing a fixture-owned parent makes cleanup fail
closed. Core expected inventory, machine discovery topologies, and the machine
SKU are removed before the corresponding instance types and rack hierarchy.
Flow power-shelf components and BMC rows are removed alongside the compute and
switch fixtures, so the periodic inventory mirror cannot leave scenario-owned
tombstones behind.

## Parameters

| Parameter | Type | Default | Description |
| --- | --- | --- | --- |
| `skip` | boolean | `false` | Skip mock-data cleanup. |
| `confirm` | boolean | `false` | Required acknowledgement before deleting the deterministic dataset. |
| `require_all_databases` | boolean | `false` | Fail if an expected NICo database is absent. Keep false for resilient teardown. |
| `scenario` | string | `large-ai-factory` | Dataset identifier used by the populate task. |
| `organization` | string | `test-org` | NICo organization used by the populate task. |
| `seed` | integer | `20260812` | Seed used to derive deterministic identifiers. |
| `sites` | integer | `2` | Site count used during population. |
| `tenants` | integer | `12` | Tenant count used during population. |
| `racks_per_site` | integer | `8` | Rack count per site used during population. |
| `compute_trays_per_rack` | integer | `18` | Compute tray count per rack used during population. |
| `switches_per_rack` | integer | `2` | Switch count per rack used during population. |
| `power_shelves_per_rack` | integer | `4` | Power shelf count per rack used during population. |
| `vpcs_per_tenant_per_site` | integer | `2` | VPC count per tenant and site used during population. |
| `subnets_per_vpc` | integer | `4` | Subnet count per VPC used during population. |
| `machine_utilization_percent` | integer | `70` | Utilization used during population. |
| `historical_tasks` | integer | `250` | Historical task count used during population. |

## Example

```yaml
tasks:
  destroy-mock-aifactory-data:
    run_when: always
    confirm: true
    require_all_databases: false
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
  destroy-nico-microk8s:
    - destroy-mock-aifactory-data
    - destroy-nico
```

The NICo PostgreSQL databases are removed by the `destroy-nico-prerequisites`
stage of [`destroy-nico`](destroy-nico.md), so run this task before
`destroy-nico` in the same workflow. With the default
`require_all_databases: false`, it still succeeds after an interrupted or
partial deployment where some databases are absent.

Use the same scenario, organization, seed, and scale controls used for
population. When `require_all_databases` is true, cleanup checks every required
database and cleanup schema before beginning any deletion. When false, absent
or incompatible databases are reported as skipped while compatible databases
are cleaned independently.
