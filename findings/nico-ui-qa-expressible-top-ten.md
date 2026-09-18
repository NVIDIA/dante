# NICo UI QA reconstruction: current-UI top ten

This second audit selects ten QA tests that the browser can meaningfully
express at the audited revisions in [README.md](./README.md). The selection is
designed as a set cover: it favors a new resource family, method, or important
request/response contract over a larger test that repeats already-selected
surface.

## Selection rules

A candidate passes the current-UI gate when all of the following are true:

1. Its central action can be performed through a visible UI workflow today.
2. Its central outcome has a user-visible assertion: canonical detail, status
   history, relationship, updated value, terminal state, or disappearance.
3. Stable external prerequisites such as a site capability, free machine,
   existing OS/IP block, or pre-created NSG may be supplied as fixtures.
4. Unsupported fixture setup is disclosed and is not counted as UI/API
   coverage.

After that gate, candidates were ranked with these priorities:

- 40% action and assertion parity with the QA test
- 30% marginal resource/method/field coverage after higher-ranked selections
- 20% integration depth and state convergence
- 10% deterministic setup, cleanup, and recording clarity

The first three tests form the integration spine. The later tests are sometimes
smaller on purpose: each closes a distinct current UI/API surface.

## Ranked top ten

| Rank | QA test | Parity | Marginal surface added | Why it is in the ten |
| --- | --- | --- | --- | --- |
| 1 | **T4885912** — `test_reboot_instance_with_custom_ipxe` | Full | Instance create/detail/PATCH/reboot/status/delete plus transitive provider, capacity, VPC, and prefix lifecycles | Broadest coherent workflow that is fully browser-driveable. It is the suite's integration spine. |
| 2 | **T3090826** — `test_update_allocation` | Full | Allocation POST/PATCH/detail/delete, Reserved Instance Type constraint, machine lookup, type association lifecycle | Best provider-side umbrella and the selected source for Allocation update semantics. |
| 3 | **T6284231** — `test_update_instance_to_auto_prefix_selection` | Full final-state parity | Instance interface replacement from `vpcPrefixId` to `vpcId + ipFamilies`, asynchronous reconciliation | Adds a high-value advanced Instance/network contract without needing an absent UI domain. |
| 4 | **T4885939** — `test_update_subnet` | Full | Classic VPC plus Subnet POST/PATCH/detail/delete | Closes the classic address-space family; the FNN-only tests do not cover it. |
| 5 | **T4885979** — `test_update_vpc_prefix` | Full | FNN VPC Prefix POST/PATCH/detail/delete | Closes prefix update semantics; prefix use in #1 and #3 only covers create/read/delete. |
| 6 | **T4991040** — `test_update_infiniband_partition` | Full, environment-gated | InfiniBand partition POST/PATCH/detail/delete and Ready/deletion convergence | Covers the complete mutable InfiniBand family at an allocation-backed site. |
| 7 | **T5968206** — NVLink `test_delete_then_get` | Full, environment-gated | NVLink logical-partition POST/detail/delete/404 | Uses a passing dynamic nicocli test rather than the tempting but strict-xfail update case. |
| 8 | **T5123705** — `test_update_vpc_add_security_group` | Full central action; fixture-conditioned | NSG list plus VPC attach/detail/detach | The only honest current NSG match. It requires an existing Ready NSG and does not claim NSG CRUD/rule coverage. |
| 9 | **T3090757** — `test_update_tenant_account_success` | Full, two-context/fixture-gated | Current Tenant, account list/detail, invitation acceptance PATCH | Adds the Tenant Account state transition and role boundary. A provider can create the invitation; the invited tenant accepts it. |
| 10 | **T6113889** — `test_update_instance_type_name` | Full | Instance Type POST/PATCH/detail/delete and provider/site context | Closes Instance Type PATCH, which appears only as setup create/delete in the integration spine. |

`T3090757` is duplicated in the QA repository: it also marks
`tests/api/tenant/test_api_tenant_account.py::test_get_tenant_accounts_success`.
This ranking means the acceptance test in
`tests/api/tenant/test_api_tenant_account_update.py`, so implementations and
artifact names must include the fully qualified test name as well as the ID.

## Implementation blueprints and exact QA evidence

### 1. T4885912 — custom-iPXE reboot

- Source: `forge-qa-automation/tests/api/instance/test_api_instance_reboot.py:15-87`
- Fixture chain: `forge-qa-automation/lib/api/utils.py:2310-2467`
- Browser workflow: in provider context, create/select an Instance Type,
  associate an eligible machine, and create a Reserved Allocation. In tenant
  context, create an FNN VPC and prefix, launch an Instance, wait for Ready,
  edit the iPXE script, then use Reboot with custom iPXE.
- Assert in the recording: resource names/IDs, saved iPXE text, pre-reboot
  status-history baseline, `Rebooting` when observable, a later Ready state,
  and a new Ready status-history entry. Delete in dependency order.
- UI evidence: [workflow definitions](../src/dsx/nico-ui/app.js#L2727),
  [client methods](../src/dsx/nico-ui/api/nico-client.js#L508), and
  [existing lifecycle spec](../src/dsx/nico-ui/tests/e2e/instance-crud.spec.js#L41).

### 2. T3090826 — Allocation update

- Source: `forge-qa-automation/tests/api/allocation/test_api_allocation.py:411-571`
- Browser workflow: select an eligible machine; create an Instance Type when
  needed; associate it; create an Allocation with one Reserved Instance Type
  constraint; update name and description; verify canonical detail; delete the
  Allocation, association, and disposable type.
- Assert in the recording: selected tenant/site/type, constraint value,
  Registered state, updated values, and row disappearance.
- UI evidence: [Allocation and type workflows](../src/dsx/nico-ui/app.js#L2703),
  [Allocation client](../src/dsx/nico-ui/api/nico-client.js#L442), and
  [existing browser coverage](../src/dsx/nico-ui/tests/e2e/provider-crud.spec.js#L113).

### 3. T6284231 — automatic VPC-prefix selection on update

- Source: `forge-qa-automation/tests/api/instance/test_api_instance_auto_vpc_prefix.py:269-357`
- Fixture chain: `auto_prefix_setup` at lines 18-177 in the same file.
- Browser workflow: establish a one-prefix FNN VPC; create an Instance with an
  explicit `vpcPrefixId` interface; edit Interfaces JSON to use the VPC ID and
  `ipFamilies: ["IPv4"]`; wait for Ready.
- Assert in the recording: final canonical Instance detail contains exactly
  one VPC-selected interface and a visible assigned IP in the known prefix.
  The QA test documents a transient old-plus-new interface state; do not make
  the video test flaky by requiring that short-lived state.
- UI evidence: [advanced Instance fields](../src/dsx/nico-ui/app.js#L2630) and
  [request normalization](../src/dsx/nico-ui/app.js#L2262).

### 4. T4885939 — Subnet update

- Source: `forge-qa-automation/tests/api/subnet/test_api_subnet.py:215-248`
- Fixtures: class VPC at lines 76-93 and existing IPv4 block lookup at lines
  95-122.
- Browser workflow: create a classic Ethernet VPC, create address space (which
  dispatches to Subnet for a classic VPC), update its description, verify
  detail, delete it, then delete the VPC.
- Assert in the recording: endpoint-selected resource kind, CIDR/prefix length,
  updated description, Ready state, and deletion.
- UI evidence: [address-space workflows](../src/dsx/nico-ui/app.js#L2716) and
  [Subnet client](../src/dsx/nico-ui/api/nico-client.js#L358).

### 5. T4885979 — VPC Prefix update

- Source: `forge-qa-automation/tests/api/vpc_prefix/test_api_vpc_prefix_crud.py:562-650`
- Fixtures: FNN/site gate and disposable VPC at lines 23-85; IP-block lookup at
  lines 142-189; cleanup at lines 236-274.
- Browser workflow: create an FNN VPC, create address space (which dispatches to
  VPC Prefix), rename the prefix, verify detail, delete it, and delete the VPC.
- Assert in the recording: FNN parent, backing IP block, prefix length, updated
  name, Ready state, and deletion.
- UI evidence: [prefix workflows](../src/dsx/nico-ui/app.js#L2719) and
  [prefix client](../src/dsx/nico-ui/api/nico-client.js#L386).

### 6. T4991040 — InfiniBand partition update

- Source: `forge-qa-automation/tests/api/infiniband_partition/test_api_infiniband_partition.py:135-226`
- Browser workflow: at a site with a Registered tenant Allocation, create a
  partition, update name/description, verify canonical detail, delete, and wait
  for disappearance.
- Assert in the recording: site, assigned fabric fields returned by NICo,
  updated values, terminal state, and deletion.
- UI evidence: [InfiniBand workflows](../src/dsx/nico-ui/app.js#L2721) and
  [client](../src/dsx/nico-ui/api/nico-client.js#L402).

### 7. T5968206 — NVLink delete then get

- Dynamic ID mapping: `forge-qa-automation/tests/nicocli/test_nvlink_partition.py:29`
- Inherited test body: `CrudTests.test_delete_then_get` in
  `forge-qa-automation/tests/nicocli/conftest.py:772-777`
- Browser workflow: at an NVLink-capable, tenant-associated site, create a
  logical partition, open canonical detail, delete, and wait until its detail
  endpoint returns 404/the row disappears.
- Assert in the recording: site capability, partition identity/status, detail,
  deletion request, and disappearance.
- UI evidence: [NVLink workflows](../src/dsx/nico-ui/app.js#L2724) and
  [client](../src/dsx/nico-ui/api/nico-client.js#L422).

### 8. T5123705 — attach and detach an NSG from a VPC

- Source: `forge-qa-automation/tests/api/network_security_group/test_api_network_security_group.py:949-978`
- Browser workflow: use a fixture-provided Ready NSG at the selected tenant and
  site; create/open a VPC; edit it to select the group; verify VPC detail; clear
  the relationship and verify it is absent.
- Assert in the recording: the selector contains only a known Ready group, the
  exact group ID appears in VPC detail after attach, and detail reports None
  after clear.
- UI boundary: [VPC form](../src/dsx/nico-ui/app.js#L2712) supports the
  relationship, but [the client](../src/dsx/nico-ui/api/nico-client.js#L382)
  intentionally provides NSG list only. The QA test's NSG fixture creation and
  deletion stay outside the browser scenario.

### 9. T3090757 — accept a Tenant Account invitation

- Source: `forge-qa-automation/tests/api/tenant/test_api_tenant_account_update.py:8-61`
- Browser workflow: provider-authenticated setup creates a disposable tenant
  invitation; a tenant-authenticated browser context opens the invited account
  and accepts it.
- Assert in the recording: the account starts Invited, the acceptance action is
  visible only to the intended tenant, the response becomes Ready/non-Invited,
  and the action disappears.
- UI evidence: [account workflows](../src/dsx/nico-ui/app.js#L2699) and
  [existing authorization spec](../src/dsx/nico-ui/tests/e2e/authorization.spec.js#L315).

### 10. T6113889 — rename an Instance Type

- Source: `forge-qa-automation/tests/api/instance_type/test_api_instance_type.py:438-539`
- Browser workflow: in provider context, create a disposable Instance Type,
  wait for canonical detail, rename it, verify the updated detail, then delete.
- Assert in the recording: provider/site ownership, original and new name,
  canonical Ready detail, and deletion.
- UI evidence: [Instance Type workflows](../src/dsx/nico-ui/app.js#L2707),
  [client](../src/dsx/nico-ui/api/nico-client.js#L464), and
  [existing browser coverage](../src/dsx/nico-ui/tests/e2e/provider-crud.spec.js#L220).

## Selected mutation-surface coverage

`L`, `C`, `R`, `U`, and `D` mean list, create, canonical detail/read, update,
and delete. This table credits actions/assertions in the browser reconstruction,
not unsupported setup performed by a fixture.

| Current UI resource | Credited surface | Selected tests |
| --- | --- | --- |
| Tenant Account | L/R/U (accept) | #9 |
| Allocation | C/R/U/D | #1, #2 |
| Instance Type | C/R/U/D | #1, #2, #10 |
| Instance Type machine association | L/C/D | #1, #2 |
| VPC | C/R/U/D | #1, #3, #4, #5, #8 |
| Subnet | C/R/U/D | #4 |
| VPC Prefix | C/R/U/D | #1, #3, #5 |
| Network Security Group | L plus VPC attach/detach | #8 |
| InfiniBand partition | C/R/U/D | #6 |
| NVLink logical partition | C/R/D | #7 |
| Instance | C/R/U/D plus status history/reboot | #1, #3 |

The current client resource map is [here](../src/dsx/nico-ui/api/nico-client.js#L11),
and all current modal workflows are declared [here](../src/dsx/nico-ui/app.js#L2699).
Normal UI bootstrap additionally loads service-account and role context, Tenant
Stats when applicable, and the paginated inventory collections. That ambient
traffic is useful regression coverage but should not replace explicit assertions
for the resource under test.

## First alternates

1. **T5999982**, `test_explicit_vni_reusable_after_vpc_delete`,
   `tests/api/vpc/test_api_vpc.py:1346-1415`: excellent VPC create/Ready/delete/
   same-VNI reuse flow. Swap it in when VNI-pool behavior is more important than
   closing Instance Type PATCH.
2. **T6092688**, `test_create_fnn_vpc_with_site_configured_routing_profile`,
   `tests/api/vpc/test_api_vpc_routing_profile.py:104-149`: clean FNN routing
   profile round trip. It is also the fallback when an NSG fixture is unavailable.
3. **T5999956**, `test_create_instance_with_explicit_ip_address`,
   `tests/api/instance/test_api_instance_explicit_ip.py:179`: explicit requested
   IP and assigned-address validation, but high overlap with #1 and #3.
4. **T3090790**, `test_machine_instance_type_association`,
   `tests/api/instance_type/test_api_instance_type_machine_association.py:13-97`:
   exact association/dissociation coverage, largely subsumed by #1 and #2.
5. **T5989981**, VPC conversion rejected while a Subnet exists,
   `tests/api/vpc/test_api_vpc.py:768-860`: the UI meaningfully represents this
   as a proactive conversion blocker, but it does not emit the rejected API
   request, so it is not in an API-surface-maximizing ten.

## Important exclusions

- **T5569773/T5569780/T5569789** and the other DPU extension-service lifecycle
  tests: no service/version/credential CRUD or deployment observability UI.
- **T6225698** VPC peering: no client, route, form, multi-org workflow, or
  peering detail.
- **T6284765** expected inventory to Flow convergence: no expected-inventory
  mutations and insufficient Flow detail.
- **T5123707** Instance NSG protected lifecycle: attach/clear is present, but
  NSG CRUD, delete-in-use, rules, and exact propagation detail are not.
- **T5486720** multi-DPU interfaces: the create JSON is authorable, but the UI
  lacks `GET /instance/{id}/interface` and the per-interface device-topology
  assertion that is central to the QA test.
- **T5968100** positive Instance Batch: strict expected failure because the QA
  nicocli fixture sends the wrong request shape. This is not a trustworthy
  source oracle yet.
- **T5999962** batch explicit-IP rejection: the UI correctly rejects the input
  before transport, so it does not cover the API's batch validation endpoint.
- Arbitrary malformed-ID and malformed-payload tests: controlled selectors and
  browser validation prevent the exact API requests. These belong in client/API
  tests, not forced UI recordings.

## Recording and execution plan

The standard Playwright config currently uses `video: "retain-on-failure"` in
[playwright.config.js](../src/dsx/nico-ui/playwright.config.js#L22), so it does
not meet the requirement that every test produce a recording. The existing
[demo config](../src/dsx/nico-ui/playwright.demo.config.js#L19) and
[video save pattern](../src/dsx/nico-ui/tests/demo/network-crud-video.spec.js#L112)
provide the implementation model.

Implement the reconstructed suite with these rules:

1. Add a dedicated QA-reconstruction Playwright project with Chromium,
   `headless: true`, one test per fully qualified QA case, a fixed 1440x900
   viewport, and `video: { mode: "on", size: { width: 1440, height: 900 } }`.
2. Save every passing or failing video under a stable path such as
   `artifacts/nico-qa/<test-id>-<qualified-name>.webm`. Do not rely on
   Playwright's retry-indexed default filenames.
3. Add a visible disclosure to each video: QA ID and qualified name, fixture or
   live backend, site/organization aliases, and run timestamp. Never display
   credentials or tokens.
4. Use `test.step` boundaries and deliberately open the canonical detail drawer
   after each material mutation so a human reviewer can see the assertion, not
   only a toast or a passing exit code.
5. Run a deterministic, stateful intercepted-NICo tier for reproducibility and
   an opt-in live tier for disposable environments. Label recordings clearly;
   fixture videos are UI/HTTP contract evidence, not proof of physical fabric
   programming.
6. Run live mutations serially with one worker. Generate unique resource names,
   maintain a per-test cleanup ledger immediately after every successful
   create, and unwind in reverse dependency order from `finally`/`afterEach`.
7. Treat Ready and Error as terminal outcomes where the source test does, poll
   asynchronous deletion to 404, and attach a small machine-readable manifest
   containing source test, audited commit, backend class, created IDs, final
   assertions, video path, and cleanup result.
8. Keep authentication material out of traces. Retain failure traces only when
   the environment's redaction policy is verified; the always-on requirement
   applies to sanitized video, not automatically to network traces.

## Suggested implementation order

1. Port #1 as the shared provider/tenant fixture spine and cleanup ledger.
2. Reuse that spine for #2, #3, and #10.
3. Add address-space helpers for #4 and #5.
4. Add capability-gated fabric helpers for #6 and #7.
5. Add fixture contracts for #8 and the dual-auth setup for #9.
6. Run the deterministic suite, verify all ten videos and manifests, then opt
   into live execution only against an explicitly disposable NICo environment.
