<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Validate NICo API Task

## Overview

`validate-nico-api` supports two validation modes. `probe` preserves the
single-request readiness check. `lifecycle` authenticates with a server-side
Keycloak service account and runs a read-only smoke suite against the real NICo
REST service. The compatibility name `lifecycle` is retained, but this mode
does not create, update, power, provision, cancel, or delete resources.

The read-only suite validates service-account initialization, API metadata,
tenant context, sites, racks, expected and discovered machines, machine detail,
instance types, allocations and allocation detail, instances and instance
detail, operating systems, VPCs and VPC detail, subnets, task-run visibility,
and audit activity. HTTP success alone is not considered a pass: response
shapes, required collections, selected IDs, detail-ID consistency, and the
minimum machine count are asserted. Bearer tokens and client secrets are never
included in task results or archived evidence.

Before authentication or any lifecycle API operation, lifecycle mode requires
the structured result from `validate-nico` to have passed. It then loads the
OpenAPI document and Git revision from the checkout used by the deployment and
requires that revision to match the deployed source revision recorded by
`diagnose-nico`. At least one runtime container image identity from
`diagnose-nico` is also required. The task fails closed if any prerequisite is
missing, a required read operation is absent, or the revisions disagree.
Checked-in mock fixtures are not used as the runtime contract.

## Parameters

| Parameter | Type | Default | Required | Description |
|---|---|---|---|---|
| `skip` | boolean | `false` | No | Skip this task |
| `validation_mode` | string | `probe` | No | `probe` or `lifecycle` |
| `url` | string | — | Probe only | Complete readiness or API URL |
| `expected_status` | integer | `200` | No | Required HTTP status |
| `timeout_seconds` | integer | `15` | No | Request timeout |
| `insecure_skip_verify` | boolean | `false` | No | Accept a lab self-signed certificate |
| `base_url` | string | Visualizer NICo REST forward | No | NICo REST base URL used by lifecycle mode |
| `token_url` | string | Visualizer Keycloak forward | No | Keycloak client-credentials token URL |
| `client_id` | string | NICo UI development client | No | Lifecycle service-account client ID |
| `client_secret` | string | NICo UI server-side secret | No | Lifecycle service-account secret; may use `NICO_LIFECYCLE_CLIENT_SECRET` |
| `organization` | string | NICo UI organization | No | Organization inserted into NICo v2 API paths |
| `environment_type` | string | `simulator` | No | `simulator`, `physical`, or `mock` evidence classification |
| `expected_machine_count` | integer | `1` | No | Minimum discovered-machine collection size |
| `source_path` | string | `configure-nico` or `checkout-nico-source` result | No | Deployed NICo checkout used to resolve the runtime API contract |
| `openapi_spec_path` | string | `rest-api/openapi/spec.yaml` | No | OpenAPI document in the deployed NICo checkout |

## Example

```yaml
tasks:
  validate-nico-api:
    url: https://nico.example.test/health
    expected_status: 200
```

Authenticated Machine-a-Tron read-only API example:

```yaml
tasks:
  validate-nico-api:
    run_when: always
    validation_mode: lifecycle
    environment_type: simulator
    expected_machine_count: 10
```

The lifecycle mode uses the private REST and Keycloak forwards configured under
`global.visualizer` unless explicit URLs are supplied. Run `diagnose-nico` and
`validate-nico` before this task. Set `run_when: always` so a failed readiness
gate is still copied into lifecycle evidence; the task records the failure and
stops before authentication or NICo API operations.

Machine-a-Tron results demonstrate authenticated read-only API behavior only.
They are not physical-machine lifecycle certification and do not demonstrate
allocation, provisioning, power, retry, cancellation, or cleanup behavior.

## Output

Probe mode records the URL, status, and request duration. Lifecycle mode also
records the full namespace and exact-workload readiness result, deployed source
revision, OpenAPI revision, source-revision correlation, runtime image and
image-ID identities, environment and certification classification,
authentication result, machine count, collection counts, selected resource
IDs, detail-ID consistency, per-operation status, and failure reasons.
