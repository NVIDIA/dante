# NICo UI QA reconstruction: strategic top five

This document preserves the first audit. These tests were selected for
integration depth and business value across the NICo API, not for immediate UI
feasibility. The status column is evaluated against the current `nico-ui`
surface at the audited revisions in [README.md](./README.md).

## Ranked workflows

| Rank | QA test | Why it matters | Current UI status |
| --- | --- | --- | --- |
| 1 | **T5569773** — `test_single_instance_single_service_full_lifecycle` | The richest DPU extension-service lifecycle: version pinning, non-automatic upgrade, explicit upgrade, metadata patching, invalid version rejection, last-writer-wins behavior, rollback, delete-in-use protection, detach, and cleanup around a real Instance lifecycle. | **Not expressible today.** The Instance form can carry existing deployment IDs, but the UI has no DPU service/version CRUD, rollout, credential, or deployment-state surface. |
| 2 | **T5123707** — `test_update_instance_add_security_group` | Creates the supporting compute/network stack, attaches an NSG to an Instance, proves delete-in-use protection, detaches it, verifies propagation, and tears the stack down. | **Partial.** Instance attach/clear is exposed. NSG CRUD, rule detail, delete-in-use submission, and propagation detail are not. |
| 3 | **T6225698** — `test_multi_tenant_peering_visible_to_both_tenants` | Exercises provider plus two tenants, tenant-account setup, IP capacity, one VPC per tenant, cross-tenant peering, and bilateral visibility. | **Not expressible today.** There is no VPC-peering client, route, form, or detail view, and one browser runtime is configured for one organization context. |
| 4 | **T6284765** — `test_expected_inventory_create_paths_converge_to_flow` | Creates expected rack/components through single and batch paths and proves they converge exactly once into Flow rack/tray inventory with metadata intact. | **Not expressible today.** Rack and hardware views are read-only; expected-inventory create/batch operations and the required Flow convergence detail are absent. |
| 5 | **T4885912** — `test_reboot_instance_with_custom_ipxe` | Builds the provider and tenant prerequisites, provisions an Instance, patches custom iPXE, triggers a custom-iPXE reboot, polls back to Ready, and reverses the resource chain. | **Fully expressible today.** This is also the first implementation priority in the current-UI top ten. |

## Source evidence

### 1. T5569773: DPU extension-service full lifecycle

- QA marker: `forge-qa-automation/tests/api/dpu_extension_service/test_api_dpu_extension_service.py:6092`
- Test: `test_single_instance_single_service_full_lifecycle` at line 6094
- Important behavior: create service V1; provision an Instance pinned to V1;
  create V2 while provisioning and prove no automatic upgrade; upgrade to V2;
  patch service metadata; reject a bogus version; create later versions; resolve
  competing changes; roll back to V1; reject deleting a used version; detach;
  delete versions and service.
- Current UI boundary: the advanced Instance forms include
  `dpuExtensionServiceDeployments`, but only as request JSON for already-known
  service/version IDs. That does not provide lifecycle or observability parity.

### 2. T5123707: Instance and NSG protected lifecycle

- QA marker: `forge-qa-automation/tests/api/network_security_group/test_api_network_security_group.py:1144`
- Test: `test_update_instance_add_security_group` at line 1146
- Important behavior: create supporting OS, Instance Type, machine association,
  Allocation, VPC/address space, NSG, and Instance; attach the NSG; reject NSG
  deletion while used; detach; verify the Instance relationship clears; delete.
- Current UI boundary: [the Instance editor](../src/dsx/nico-ui/app.js#L2729)
  exposes attach/clear, but [the API client](../src/dsx/nico-ui/api/nico-client.js#L382)
  provides NSG list only.

### 3. T6225698: cross-tenant VPC peering visibility

- QA marker: `forge-qa-automation/tests/api/vpc_peering/test_api_vpc_peering.py:1219`
- Test: `test_multi_tenant_peering_visible_to_both_tenants` at line 1223
- Important behavior: create or resolve a second tenant relationship, establish
  tenant capacity and VPCs on both sides, create a provider-mediated peering,
  and verify each tenant sees the same peering.
- Current UI boundary: VPC CRUD exists, but no `vpc-peering` collection or
  mutation is present in [the client resource map](../src/dsx/nico-ui/api/nico-client.js#L11).

### 4. T6284765: expected inventory to Flow convergence

- QA marker: `forge-qa-automation/tests/nicocli/test_expected_inventory_flow_sync.py:72`
- Test: `test_expected_inventory_create_paths_converge_to_flow` at line 73
- Important behavior: expected rack, expected machines/switches/power shelves,
  batch creation, convergence into Flow rack/tray inventory, deduplication, and
  metadata/position checks.
- Current UI boundary: the browser can inspect rack/machine data, but has no
  expected-inventory mutation surface and cannot assert the full Flow model.

### 5. T4885912: custom-iPXE reboot

- QA marker: `forge-qa-automation/tests/api/instance/test_api_instance_reboot.py:15`
- Test: `test_reboot_instance_with_custom_ipxe` at line 17
- Transitive fixture: `fresh_instance` in
  `forge-qa-automation/lib/api/utils.py:2310-2467`
- Important behavior: site, tenant, existing IP block, machine and OS; create
  Instance Type and association, Allocation, FNN VPC and prefix, and Instance;
  patch the iPXE script; reboot with custom iPXE; return to Ready; reverse the
  chain.
- Current UI evidence: [Instance create/edit/reboot/delete workflows](../src/dsx/nico-ui/app.js#L2727),
  [client lifecycle and status-history methods](../src/dsx/nico-ui/api/nico-client.js#L508),
  and [existing browser lifecycle coverage](../src/dsx/nico-ui/tests/e2e/instance-crud.spec.js#L41).

## Strategic runners-up

- **T5569780**, `test_two_instances_gradual_rollout`: staged DPU service
  rollout across two Instances.
- **T5569789**, `test_four_services_combined_update`: multi-service deployment
  replacement in one Instance update.
- **T6180463**, DPU extension-service observability end to end.
- **T3740820**, InfiniBand-capable Instance provisioning; broad setup, although
  its literal test does not attach the created partition to the Instance.
- **T6284231**, update an Instance from an explicit FNN prefix to automatic
  VPC-prefix selection. This survives the current-UI filter and appears in the
  current top ten.
- **T5486720**, multi-DPU Ethernet interface topology. The create payload is
  authorable in the UI, but the UI lacks the QA test's canonical
  `GET /instance/{id}/interface` assertion path.

## Planning conclusion

The strategic list is a product-roadmap list, not the first Playwright batch.
Implement T4885912 and the rest of the [current-UI top ten](./nico-ui-qa-expressible-top-ten.md)
first. Promote the other four only after their central resource domains and
assertion views exist in the UI; passing IDs through a generic JSON textarea is
not sufficient parity.
