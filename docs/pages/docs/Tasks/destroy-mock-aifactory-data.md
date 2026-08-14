# destroy-mock-aifactory-data

Removes the deterministic rows created by `populate-mock-aifactory-data` from
the five NICo-owned PostgreSQL databases. The task leaves unrelated application
and platform data untouched and safely reports absent databases as skipped by
default, which makes it suitable for interrupted destroy lifecycles.

## Parameters

| Parameter | Type | Default | Description |
| --- | --- | --- | --- |
| `skip` | boolean | `false` | Skip mock-data cleanup. |
| `confirm` | boolean | `false` | Required acknowledgement before deleting the deterministic dataset. |
| `require_all_databases` | boolean | `false` | Fail if an expected NICo database is absent. Keep false for resilient teardown. |
| `scenario` | string | `large-ai-factory` | Dataset identifier used by the populate task. |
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
  destroy-nico-microk8s-spark:
    - destroy-nico-core
    - destroy-mock-aifactory-data
    - destroy-nico-prerequisites
```
