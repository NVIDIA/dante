<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# reset-nico-simulator-site

Retire an instructor-owned simulator site's ingestion through NICo, then remove
its dedicated Core/Flow namespaces and PostgreSQL state. Clean up tenant
instances, allocations and Expected inventory first, or enable
`cleanup_workshop_resources`. The task refuses a protected site, mismatched
deployment marker or namespace bound to another site UUID.

## Parameters

| Parameter | Default | Meaning |
| --- | --- | --- |
| `skip` | `false` | Skip the reset |
| `cleanup_workshop_resources` | `false` | Delete tenant resources belonging to this dedicated site, then Expected machines and racks before deregistration. Verify switch/shelf ownership and let native site deletion remove those declarations. Include global OS/SSH records whose names start with `workshop-<site UUID>-`; refuse associations to other sites and wait for each deletion |
| `confirm` | `false` | Explicitly select destructive reset of the declared site |
| `name` | Required | Core namespace and owner used by the `deploy-mirage` site stage |
| `fleet_name` | Empty | Connector fleet owner; setting it requires the RMS/simulator fields below and enables deletion of owned routing attachments |
| `rms_namespace` | Empty | Dedicated RMS namespace |
| `simulator_namespace` | Empty | Dedicated hardware simulator namespace |
| `simulator_name` | Empty | Hardware simulator instance name |
| `site_id` | Current owned namespace annotation | Exact registration UUID; an explicit value must match the owned namespaces |
| `site_name` | Required | Exact REST site name |
| `deployment_id` | Required | Deployment identity stored in the REST description |
| `protected_site_ids` | None | Additional protected registrations |
| `protected_namespaces` | None | Additional protected namespaces |
| `database_namespace` | `postgres` | Namespace containing the owned `<name>-pg` cluster |
| `source_path` | Required | NICo source checkout containing its REST contract |
| `api_base_url` | Required | NICo REST origin |
| `api_token_url` | Required | OAuth client credentials token endpoint |
| `api_client_id` | Required | Provider service account client ID |
| `api_client_secret` | Required | Provider client secret; keep the workspace private |
| `organization` | Required | NICo organization |
| `timeout_seconds` | `900` | Overall reset deadline, 1–3600 seconds |

## Example

Add this task to the existing private factory workspace; retain its configured
SSH, Kubernetes, API credentials, `block_on_exit: always` and Visualizer.

```yaml
tasks:
  reset-nico-simulator-site:
    confirm: true
    cleanup_workshop_resources: true
    name: workshop-core
    site_id: REPLACE_WITH_CURRENT_WORKSHOP_SITE_UUID
    site_name: REPLACE_WITH_CURRENT_WORKSHOP_SITE_NAME
    deployment_id: REPLACE_WITH_CURRENT_DEPLOYMENT_ID
    source_path: /absolute/path/to/infra-controller
    api_base_url: http://127.0.0.1:18388
    api_token_url: http://127.0.0.1:18082/realms/nico/protocol/openid-connect/token
    api_client_id: REPLACE_WITH_PROVIDER_CLIENT
    api_client_secret: REPLACE_WITH_PRIVATE_SECRET
    organization: test-org
workflows:
  reset-site:
    - reset-nico-simulator-site
```

```bash
src/dante/dante --workspace /absolute/path/to/private-workspace execute --workflow reset-site
```

The task waits for site and inventory disappearance after NICo accepts its
asynchronous cascade. It removes only owned Core/Flow namespaces, the owned
database cluster and its exact data claims. Optional fleet cleanup removes the RMS routing ConfigMap
and StratumSIM runtime Service only when both carry the matching fleet owner
and registration UUID. It preserves the shared NICo REST,
Vault, Temporal and PostgreSQL operator services. The namespace-scoped Vault
role remains reusable for the next registration.

Expected machine declarations are removed while the registration still exists. The
pinned NICo REST cascade otherwise tries to delete hosts before their Expected
Machine references, which can block the cascade on a database foreign key.
Switch and power-shelf declarations remain until native site deletion removes
their REST records. Their individual DELETE endpoints invoke Core, which
rejects deletion while discovered components reference the expected BMC MACs.
The owned Core namespace is retired after the REST cascade finishes.

RMS and StratumSIM hardware have separate ownership and cleanup steps. Global
OS/SSH records are included only when `cleanup_workshop_resources` is enabled
and their names carry the registration-specific prefix.
Run the factory preparation workflow to obtain a fresh site UUID and re-ingest
the rack. Workshop progress and created-resource bindings are scoped to that
UUID. A failed or uncertain write is never automatically replayed; inspect
the recorded outcome before recovery.

Dry-run validates the declared scope through the clients without contacting
the cluster or deleting a registration. It does not prove live reset or replay.

Infrastructure deletion preserves normal Pod termination grace. Each Core/Flow namespace and database wait allows up to ten minutes, bounded by the overall reset deadline. If an interrupted reset already removed the Core namespace, inspect the recorded site UUID and remaining owned resources before supplying that exact `site_id` for recovery; do not select a new registration.
