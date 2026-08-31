<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# NICo UI incubator

This independently buildable UI is incubated in DANTE for deployment convenience. Its source, API clients, tests, and generated static artifact remain isolated so the directory can move to a dedicated repository later without changing the NICo API contract.

## Data boundaries

- Hardware, sites, racks, machines, DPUs, firmware, tenants, IP Blocks, networking, allocations, instances, and lifecycle operations use the versioned NICo REST API exclusively.
- The browser never reads PostgreSQL and live mode has no database or static-fixture fallback.
- Kubernetes workload and pod status is the sole separate data source. DANTE exposes a read-only, path-restricted proxy to the Kubernetes API.
- `mock-data.js` is loaded only when `config.js` explicitly selects `dataMode: "mock"` for local UI development.

The API clients are separated under `api/`. `adapters/view-models.js` converts canonical NICo and Kubernetes responses into presentation models; it does not persist or invent backend state.

Collection requests follow the NICo `X-Pagination` response header until every
page is loaded. If a later page or a separate collection fails, records already
returned remain visible and the page identifies the failed resource, site, HTTP
status, and unavailable page. A successful empty response stays empty; live
mode never substitutes fixture data. A successful response with a malformed
collection shape is reported as unavailable instead of being treated as an
empty collection. A 100-page per-collection safety limit also terminates a
nonconforming endpoint that returns endless unique full pages without
pagination metadata; completed pages remain visible as a partial collection.

Collection counts use three distinct states: an exact `0` means the API
successfully returned an empty collection, `—` means the first request failed
before any records were available, and `N+` means `N` records were returned
before a later page failed. Site-scoped warnings also retain the overall
failure count so switching sites does not hide failures from another site.

The active-site selector scopes machines, racks, instances, networks, task
runs, audit activity, operating systems, and SSH key groups using their
canonical site fields and associations. Records without site provenance are
not attributed to every site. Machine allocation is derived from the machine's
own `instanceId` and `tenantId`, with the separate instance collection used only
to supplement missing relationships. Tenant-perspective Instance Type capacity
uses canonical NICo `allocationStats`; the tenant-only query is omitted for a
provider-only session, and a dual-role provider perspective does not display
the current Tenant's statistics. Provider capacity is labeled and derived from
provider-authorized Machine inventory. API capacity labels preserve the
contract's distinction between machines assigned to an instance type, machines
allocated to tenants, machines in use, and the maximum allocatable to one
tenant.

Task-run collection responses are treated as summaries. Opening a task issues
one bounded, site-scoped detail request with `includeStats=true`; cumulative
progress includes completed, failed, terminated, and skipped targets. A detail
failure remains local to that drawer and does not turn the successful task-run
collection into an unavailable collection.

The NICo REST contract does not expose credential inventory. The Configuration
page reports that limitation explicitly rather than presenting a successful
empty collection or a non-functional inventory action. Credential mutation and
rotation-convergence endpoints are not represented as credential-list data.

Kubernetes controller kinds and Pods are collected independently. Successful
controller results remain visible when another Kubernetes kind fails, and Pod
restart counts are shown as unavailable when the Pod collection fails. A NICo
organization-context failure does not hide independently collected Kubernetes
health.

## Build and test

```bash
npm run check
npm test
npm run build
```

### Browser end-to-end tests

The Playwright suite runs the built browser application in live-data mode while
intercepting the NICo REST boundary with a stateful, deterministic API. The CRUD
workflows exercise requests through the web UI. A separate contract case sends
deliberately invalid requests through the browser's configured NICo client to
ensure the fixture rejects noncanonical payloads. The suite verifies request
payloads, canonical collection refresh after mutations, provider/tenant
capability differences, cross-tenant 403 non-disclosure, totals,
related-resource navigation, status history, and instance polling through
`Ready`/`Error`. Tenant Accounts, Allocations, Instance Types, machine
associations, and Instances are all exercised through asynchronous canonical
detail convergence; deletion is not considered complete until the detail API
returns `404`.

```bash
npm ci
npm run test:e2e:install
npm run test:e2e
```

Failure artifacts are written to `test-results/`, and the HTML report is
written to `playwright-report/`. Both directories are ignored by Git.

The same selectors can validate a NICo UI served by a DANTE Visualizer and
backed by the NICo configuration running in Kubernetes. Point the read-only
live profile at the complete `/nico-ui/` URL. Supply a JWT only when the
deployment does not use DANTE development authentication.

```bash
NICO_UI_E2E_BASE_URL=http://127.0.0.1:8888/nico-ui/ \
NICO_UI_E2E_TOKEN="YOUR_SHORT_LIVED_JWT" \
npm run test:e2e:live
```

Set `NICO_UI_E2E_EXPECTED_ROLE` to `Provider admin` or `Tenant admin` to assert
the deployed authorization context. A tenant run can also set
`NICO_UI_E2E_FORBIDDEN_INSTANCE_ID` to a known instance owned by another tenant;
the test requires both inventory non-disclosure and a direct 403 or 404 from
the browser's authorized API session.

Live mutations are fail-closed and skipped unless
`NICO_UI_E2E_ALLOW_MUTATIONS=1` is set. Use only a disposable test tenant and
unassigned machine. The suite creates uniquely prefixed resources, verifies
them through refreshed UI inventory, and performs cleanup through the same UI.
An interrupted process can still leave resources behind, so the required
`e2e-` name prefix is also the cleanup marker.

`NICO_UI_E2E_UNASSIGNED_MACHINE_ID` must identify a Machine returned to the
provider session at `NICO_UI_E2E_SITE_ID`, in `Ready` or `Reset`, with no
existing Instance Type association, and capable of satisfying the disposable
Instance Type used by the workflow.

The allocation update and two-instance batch require at least two disposable,
currently allocatable units on `NICO_UI_E2E_INSTANCE_TYPE_ID`. The harness
requires `NICO_UI_E2E_DISPOSABLE_CAPACITY_UNITS` to be an integer of at least
`2` as an explicit operator acknowledgement; NICo remains the authority and
the run fails if that capacity is not actually available. The single-instance
workflow is terminated before batch launch, so the suite never intentionally
consumes more than two test units at once.

The live provider workflow creates, updates, and removes an invitation, but it
does not accept it. Acceptance requires a separate authenticated session for
the invited tenant organization and is covered by the deterministic suite.
No live invitation-acceptance step runs unless a future deployment profile
explicitly adds that separate tenant context and workflow.

Provider mutation inputs:

```bash
export NICO_UI_E2E_BASE_URL=http://127.0.0.1:8888/nico-ui/
export NICO_UI_E2E_ALLOW_MUTATIONS=1
export NICO_UI_E2E_NAME_PREFIX=e2e-nico-ui
export NICO_UI_E2E_SITE_ID=DISPOSABLE_SITE_ID
export NICO_UI_E2E_TENANT_ID=DISPOSABLE_TENANT_ID
export NICO_UI_E2E_INSTANCE_TYPE_ID=EXISTING_INSTANCE_TYPE_ID
export NICO_UI_E2E_UNASSIGNED_MACHINE_ID=DISPOSABLE_UNASSIGNED_MACHINE_ID
export NICO_UI_E2E_INVITABLE_TENANT_ORG=DISPOSABLE_INVITABLE_ORG
export NICO_UI_E2E_DISPOSABLE_CAPACITY_UNITS=2
export NICO_UI_E2E_PROVIDER_TOKEN=SHORT_LIVED_PROVIDER_ADMIN_JWT
npm run test:e2e:live
```

Tenant instance mutation inputs add the networking and operating-system IDs:

```bash
export NICO_UI_E2E_BASE_URL=http://127.0.0.1:8888/nico-ui/
export NICO_UI_E2E_ALLOW_MUTATIONS=1
export NICO_UI_E2E_NAME_PREFIX=e2e-nico-ui
export NICO_UI_E2E_SITE_ID=DISPOSABLE_SITE_ID
export NICO_UI_E2E_TENANT_ID=DISPOSABLE_TENANT_ID
export NICO_UI_E2E_INSTANCE_TYPE_ID=EXISTING_INSTANCE_TYPE_ID
export NICO_UI_E2E_VPC_ID=DISPOSABLE_VPC_ID
export NICO_UI_E2E_OPERATING_SYSTEM_ID=TEST_OPERATING_SYSTEM_ID
export NICO_UI_E2E_SUBNET_ID=DISPOSABLE_SUBNET_ID
export NICO_UI_E2E_DISPOSABLE_CAPACITY_UNITS=2
export NICO_UI_E2E_TENANT_TOKEN=SHORT_LIVED_TENANT_ADMIN_JWT
npm run test:e2e:live
```

The production artifact has no runtime package dependencies. The development
toolchain uses Playwright for browser tests. The build copies reviewed static
sources into `dist/`. DANTE runs `node scripts/build.js --embed` before
compiling so the report Visualizer can serve the same artifact directly from
its Go binary.

For local fixture development, serve `dist/` from an HTTP server after building. In a DANTE workflow, enable `global.visualizer.nico_ui`; the Visualizer injects live runtime configuration, serves the UI at `/nico-ui/`, and publishes `NICo UI` in the **Links** section. No UI assets or web container are copied to Spark. The existing NICo REST lifecycle owns the API and read-only Kubernetes backend tunnels.

By default, live authentication uses a short-lived JWT from browser session storage:

```javascript
sessionStorage.setItem("nico.jwt", "YOUR_JWT")
location.reload()
```

Generated DANTE NICo development workspaces instead enable
`global.visualizer.nico_ui.development_auth`. In that mode the Visualizer
obtains and refreshes a short-lived service-account token server-side and
overrides the `Authorization` header on NICo REST proxy requests. Neither the
development client secret nor its JWT is sent to browser JavaScript. DANTE
configures the service account's organization-scoped roles through Keycloak's
supported administration interface. The DANTE development-auth contract always
grants that identity both `NICO_PROVIDER_ADMIN` and `NICO_TENANT_ADMIN` for the
configured organization. When `developmentAuthEnabled` is present in DANTE's
generated configuration, the UI exposes each perspective only after its
admin-only canonical `current` endpoint succeeds; a missing or rejected role
context stays hidden. For
browser-token authentication, the UI derives roles from the signed JWT claims;
an identity with no recognized claim remains read-only. Role presentation never
replaces NICo authorization: every resource and mutation still passes through
the official REST API, and a `403` removes the rejected action for the session.

The page loads the same Kaizen UI Foundations 1.7.0 stylesheets used by DANTE's report visualizer and includes local fallback styles. Deterministic, OpenAPI-aligned demo records live in `mock-data.js`; `app.js` adapts those records into the UI.

## Included workflows

- Site onboarding and Day 0 readiness.
- Kubernetes component management across NICo Core, REST/workflow, Temporal, data/security, MetalLB, and DOCA Platform/DPF.
- Machine, rack, DPU, health, firmware, and attestation inspection.
- Tenant Account invitation, capability replacement, acceptance, and deletion.
- Allocation and allocation-constraint create, update, and deletion, with
  repeatable site-scoped Instance Type and root IP Block selectors for every
  constraint resource.
- Instance Type create, update, deletion, and Machine association management,
  including multi-select association from eligible Machines returned by NICo.
- VPC, subnet, IP, security, and NVLink summaries.
- Single and batch Instance launch, full update projections, reboot/status
  history, related Machine/Allocation navigation, and termination.
- Task runs, repair cases, audit activity, operating systems, and SSH keys, plus an explicit unsupported state for credential inventory.

## Included interaction

- Navigate between workflow-oriented sections.
- Select a site and reconcile its health, capacity, allocation, and activity.
- Filter machines by text or lifecycle status, choose visible columns, and
  paginate the complete result set.
- Open stable `#machines/<machine-id>` links directly; the selected site follows
  the linked machine's scope.
- Filter Kubernetes components by name, state, or namespace and inspect readiness, restarts, versions, and recent observations.
- Select resources to open operational detail drawers.
- Run API-authorized CRUD workflows with site-capability and tenant-scope gates;
  accepted asynchronous changes are refreshed and polled from canonical NICo
  detail endpoints before the UI reports convergence.
- Toggle light and dark themes.

## Data model

The mock records follow the major NICo OpenAPI objects and identifiers,
including `Site`, `Machine`, `InstanceType`, `IpBlock`, `TenantAccount`, `Allocation`,
`VPC`, `Subnet`, `Instance`, and `TaskRun`. Explicit local mock mode remains a
read-only presentation fixture. Browser CRUD tests instead run the live client
against a stateful, authorization-aware REST fixture so mutations, refreshes,
status transitions, and deletion propagation are observable end to end.
