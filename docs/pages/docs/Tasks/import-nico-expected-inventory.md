<!-- SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved. -->
<!-- SPDX-License-Identifier: Apache-2.0 -->

# import-nico-expected-inventory

Reconciles a complete inventory manifest through NICo REST Expected Resource APIs. It validates all entries and selected API routes before writing, lists each collection with pagination, and reads back each write. Reruns resume from current API state. It never deletes records or imports into a protected site.

The site must already be Registered. Expected records describe intended equipment; successful import does not establish discovery, readiness, power control, firmware support, or workload provisioning. Obtain MACs and serial numbers from the configured simulator and verify them against live endpoints before producing the manifest. Do not derive duplicate default MACs into expected records.

| Parameter | Default | Description |
| --- | --- | --- |
| `skip` | `false` | Skip the task. |
| `source_path` | Required | Local NICo checkout containing the deployed REST OpenAPI contract. |
| `inventory_file` | Required | JSON manifest; relative paths resolve against the workspace. Maximum 32 MiB and 20000 entries. |
| `site_id` | Registration task result | Explicit target site UUID. Each manifest entry must match it. |
| `protected_site_ids` | `[]` | Existing sites that must never receive this inventory, such as the vmctl site. |
| `api_base_url` | Required | REST origin or proxy prefix without `/v2/org/...`. |
| `api_token_url` | Required | OAuth client-credentials endpoint. |
| `api_client_id` | Required | Provider service-account ID. |
| `api_client_secret` | Required | Private credential; excluded from reports. |
| `organization` | Required | NICo organization. |
| `concurrency` | `8` | Concurrent independent reconciliations, 1 to 32. All rack writes finish before device writes. In-flight writes drain on a sibling failure. |
| `request_timeout_seconds` | `120` | Per-request deadline for synchronous workflows, 1 to 600 seconds. |
| `timeout_seconds` | `900` | Overall deadline, 1 to 7200 seconds. |
| `machine_batch_size` | `100` | New compute records per sequential batch, 0 disables batching, default 100. |

Example manifest (replace identities and site UUID with observed values):

```json
[
  {
    "Kind": "expected-machine",
    "SiteID": "00000000-0000-4000-8000-000000000001",
    "ManagementMAC": "02:00:00:00:00:01",
    "Desired": {"chassisSerialNumber": "observed-chassis-serial"},
    "CreateCredentials": {"DefaultBMCUsername": "operator", "DefaultBMCPassword": "replace-privately"}
  }
]
```

Supported kinds are `expected-machine`, `expected-rack`, `expected-switch`, and `expected-power-shelf`. Racks use `RackID` and `Desired.rackProfileId`. Switches require `Desired.switchSerialNumber` and `Desired.nvosMacAddresses`; power shelves require `Desired.shelfSerialNumber`. Other returned mutable fields can be supplied in `Desired`. Create credentials are sent only for a new record; `RotateCredentials` explicitly requests rotation on an existing one.

```yaml
tasks:
  import-nico-expected-inventory:
    source_path: /srv/source/infra-controller
    inventory_file: expected-inventory.json
    site_id: 00000000-0000-4000-8000-000000000001
    protected_site_ids: [00000000-0000-4000-8000-000000000002]
    api_base_url: https://nico.example.com
    api_token_url: https://identity.example.com/realms/nico/protocol/openid-connect/token
    api_client_id: simulator-provider
    organization: lab
workflows:
  import-inventory:
    - import-nico-expected-inventory
```

Use `global.block_on_exit: always` and `global.visualizer.enabled: true`. Supply the secret in a private workspace or `DANTE_TASKS_IMPORTNICOEXPECTEDINVENTORY_APICLIENTSECRET`; YAML does not interpolate shell variables. Run `dante execute --workspace <workspace> --workflow import-inventory`.

Results report completed/total counts, actions, site UUID, and whether the operation was planned. A failed import retains its completed count and stops; fix the reported failure and rerun. Credentials and complete record bodies are excluded from task results. Dry-run validates the manifest and returns a plan without network requests.
