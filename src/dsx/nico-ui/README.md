<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# NICo UI incubator

This independently buildable UI is incubated in DANTE for deployment convenience. Its source, API clients, tests, and generated static artifact remain isolated so the directory can move to a dedicated repository later without changing the NICo API contract.

## Data boundaries

- Hardware, sites, racks, machines, DPUs, firmware, tenants, networking, allocations, instances, and lifecycle operations use the versioned NICo REST API exclusively.
- The browser never reads PostgreSQL and live mode has no database or static-fixture fallback.
- Kubernetes workload and pod status is the sole separate data source. DANTE exposes a read-only, path-restricted proxy to the Kubernetes API.
- `mock-data.js` is loaded only when `config.js` explicitly selects `dataMode: "mock"` for local UI development.

The API clients are separated under `api/`. `adapters/view-models.js` converts canonical NICo and Kubernetes responses into presentation models; it does not persist or invent backend state.

## Build and test

```bash
npm run check
npm test
npm run build
```

The build has no package dependencies. It copies reviewed static sources into `dist/`. DANTE runs `node scripts/build.js --embed` before compiling so the report Visualizer can serve the same artifact directly from its Go binary.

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
supported administration interface; the UI still accesses every NICo resource
through the official REST API.

The page loads the same Kaizen UI Foundations 1.7.0 stylesheets used by DANTE's report visualizer and includes local fallback styles. Deterministic, OpenAPI-aligned demo records live in `mock-data.js`; `app.js` adapts those records into the UI.

## Included workflows

- Site onboarding and Day 0 readiness.
- Kubernetes component management across NICo Core, REST/workflow, Temporal, data/security, MetalLB, and DOCA Platform/DPF.
- Machine, rack, DPU, health, firmware, and attestation inspection.
- Tenant accounts, instance types, and compute/network allocations.
- VPC, subnet, IP, security, InfiniBand, and NVLink summaries.
- Instance launch, provisioning status, lifecycle actions, and termination.
- Task runs, repair cases, audit activity, operating systems, SSH keys, and credentials.

## Included interaction

- Navigate between workflow-oriented sections.
- Filter machines by text or lifecycle status.
- Filter Kubernetes components by name, state, or namespace and inspect readiness, restarts, versions, and recent observations.
- Select resources to open operational detail drawers.
- Search for demo machines, instances, tenants, or identifiers and press Enter.
- Exercise guarded demo actions without changing real infrastructure.
- Toggle light and dark themes.

## Data model

The mock records follow the major NICo OpenAPI objects and identifiers, including `Site`, `Machine`, `InstanceType`, `TenantAccount`, `Allocation`, `VPC`, `Subnet`, `Instance`, and `TaskRun`. The demo is intentionally stateless: actions show feedback but do not persist mutations.
