<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Deregister NICo Machines Task

## Overview

`deregister-nico-machines` deletes NICo Expected Machine records without
changing the managed-host VMs, exported networks, Multus configuration, or
NICo control plane.

The safe default combines explicitly configured `expected_machine_ids` with
records marked `created: true` in the current workflow's
`exercise-nico-machine-flow` result. Reused records are not selected from that
result. If no IDs are available, the task succeeds without opening an API
session.

For an isolated test Site, `deregister_all: true` polls until exactly one
configured Site is visible, lists its Expected Machines, and deletes every
record returned by that Site-scoped query. This is deliberately opt-in and
does not expand to other Sites in the organization.

Every REST route is validated against the deployed NICo OpenAPI document.
Authentication tokens and client secrets are not stored in results. Deletes
accept both `204 No Content` and `404 Not Found`, so repeating cleanup of an
already absent explicit ID is safe.

## Parameters

| Parameter | Type | Default | Required | Description |
| --- | --- | --- | --- | --- |
| `skip` | boolean | `false` | No | Skip Expected Machine deregistration. |
| `expected_machine_ids` | list of strings | `[]` | No | Explicit Expected Machine IDs to delete in addition to records created by `exercise-nico-machine-flow`. |
| `deregister_all` | boolean | `false` | No | Delete every Expected Machine returned for the exact configured Site. Intended for isolated test Sites. |
| `source_path` | string | Result from `configure-nico` or `checkout-nico-source` | Conditional | NICo checkout containing `rest-api/openapi/spec.yaml`. Required when records are selected. |
| `site_name` | string | `nico-local-dns-lab` | No | Exact Site resolved when `deregister_all` is enabled. |
| `api_base_url` | string | Private Visualizer NICo REST forward | No | Explicit NICo REST base URL. |
| `api_token_url` | string | Private Visualizer Keycloak forward | No | Explicit OAuth token URL. |
| `api_client_id` | string | Visualizer NICo UI development client ID | No | Provider-admin service-account client ID. |
| `api_client_secret` | string | `NICO_MACHINE_FLOW_CLIENT_SECRET`, then Visualizer development secret | Conditional | Provider-admin service-account secret. |
| `api_organization` | string | Visualizer NICo UI organization | No | Organization used in NICo REST paths. |
| `api_insecure_skip_verify` | boolean | `false` | No | Trust an explicitly selected lab endpoint with a self-signed TLS certificate. |
| `poll_interval_seconds` | integer | `5` | No | Delay between Site visibility observations. |
| `discovery_timeout_seconds` | integer | `900` | No | Site visibility deadline when `deregister_all` is enabled. |

## Examples

Delete only records created earlier in the same workflow:

```yaml
tasks:
  deregister-nico-machines:
    source_path: /home/devtech1/nico/infra-controller
    site_name: nico-local-dns-lab
    api_client_id: ncx-service
    api_organization: test-org
```

Clean every Expected Machine from an isolated test Site even when the
registration result is unavailable:

```yaml
tasks:
  deregister-nico-machines:
    source_path: /home/devtech1/nico/infra-controller
    site_name: nico-local-dns-lab
    api_client_id: ncx-service
    api_organization: test-org
    deregister_all: true
```

## Output

The result records whether all-Site mode was used, the resolved Site identity,
the selected Expected Machine IDs, the successfully removed IDs, and
secret-free evidence for every authenticated API operation.
