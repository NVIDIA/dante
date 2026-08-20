<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Validate NICo API Task

## Overview

`validate-nico-api` supports two validation modes. `probe` preserves the
single-request readiness check. `lifecycle` authenticates with a server-side
Keycloak service account and exercises discovery, machine ingestion,
allocation, instance provisioning, optional machine power, and resource
deletion against the real NICo REST service.

Lifecycle validation asserts resource and associated task or task-run state
transitions and deletion convergence. HTTP success alone is not considered a
pass. Bearer tokens and client secrets are never included in task results or
archived evidence.

Before authentication or any lifecycle API operation, lifecycle mode requires
the structured result from `validate-nico` to have passed. It then loads the
OpenAPI document and Git revision from the checkout used by the deployment and
requires that revision to match the deployed source revision recorded by
`diagnose-nico`. At least one runtime container image identity from
`diagnose-nico` is also required. The task fails closed if any prerequisite is
missing, a required lifecycle operation is absent, or the revisions disagree.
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
| `expected_machine_count` | integer | `1` | No | Minimum live machine inventory after discovery |
| `lifecycle_timeout_seconds` | integer | `600` | No | Maximum wait for each resource or task convergence |
| `poll_interval_seconds` | integer | `5` | No | State polling interval |
| `power_action` | string | `On` | No | Machine power action when power capability is enabled |
| `require_task_identifiers` | boolean | `false` | No | Require every mutating API response to return a task or task-run ID |
| `capabilities.discovery` | boolean | `true` | No | Validate discovery and machine ingestion |
| `capabilities.allocation` | boolean | `true` | No | Create, converge, and delete an allocation |
| `capabilities.instance` | boolean | `true` | No | Create and delete an instance |
| `capabilities.provisioning` | boolean | `true` | No | Require instance provisioning convergence |
| `capabilities.power` | boolean | `false` | No | Exercise the configured machine power operation |
| `allocation_request` | mapping | generated from discovery | No | Fields merged onto the generated allocation request |
| `instance_request` | mapping | generated from discovery | No | Fields merged onto the generated instance request |
| `source_path` | string | `configure-nico` or `checkout-nico-source` result | No | Deployed NICo checkout used to resolve the runtime API contract |
| `openapi_spec_path` | string | `rest-api/openapi/spec.yaml` | No | OpenAPI document in the deployed NICo checkout |

## Example

```yaml
tasks:
  validate-nico-api:
    url: https://nico.example.test/health
    expected_status: 200
```

Authenticated Machine-a-Tron lifecycle example:

```yaml
tasks:
  validate-nico-api:
    run_when: always
    validation_mode: lifecycle
    environment_type: simulator
    expected_machine_count: 10
    lifecycle_timeout_seconds: 900
    capabilities:
      discovery: true
      allocation: true
      instance: true
      provisioning: true
      power: true
```

The lifecycle mode uses the private REST and Keycloak forwards configured under
`global.visualizer` unless explicit URLs are supplied. Run `diagnose-nico` and
`validate-nico` before this task. Set `run_when: always` so a failed readiness
gate is still copied into lifecycle evidence; the task records the failure and
stops before authentication or NICo lifecycle API operations.

Machine-a-Tron results certify API and task orchestration only. They are not
physical-machine lifecycle certification. Unsupported operations must be
disabled in `capabilities`; the result records each disabled operation and its
explicit environment reason.

## Output

Probe mode records the URL, status, and request duration. Lifecycle mode also
records the full namespace and exact-workload readiness result, deployed source
revision, OpenAPI revision, source-revision correlation, runtime image and
image-ID identities, environment and certification classification,
authentication result, machine count, resource IDs, task and task-run IDs when
returned, ordered transitions, terminal states, deletion convergence,
operation status, and unsupported-operation reasons.
