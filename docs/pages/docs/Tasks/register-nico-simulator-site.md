<!-- SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved. -->
<!-- SPDX-License-Identifier: Apache-2.0 -->

# register-nico-simulator-site

Create a separate simulator Site through NICo's provider REST API. The task
requires provider service-account credentials and the deployed REST OpenAPI
contract. It performs no database writes and does not change an existing site
agent, Core service, or inventory.

The site description contains the configured deployment identifier. Reruns
reuse an exact matching name and identifier; an unrelated site with the same
name, ambiguous results, and protected site UUIDs are rejected. An uncertain
create is not blindly retried. Rerun the task to inspect the existing record.

Site creation normally returns `Pending`. Pair a dedicated site agent with its
own Core endpoint before enrollment. Creating an expected record, pairing a
site, and discovering hardware are separate verification steps.

| Parameter | Default | Description |
| --- | --- | --- |
| `skip` | `false` | Skip this task. |
| `source_path` | Required | Local NICo source containing the deployed REST OpenAPI contract. |
| `site_name` | Required | Exact name of the separate simulator site. |
| `deployment_id` | Required | Stable ownership identifier reused across runs. |
| `protected_site_ids` | Empty | Existing site UUIDs that must never be adopted. |
| `api_base_url` | Required | NICo REST origin. |
| `api_token_url` | Required | OAuth2 client-credentials endpoint. |
| `api_client_id` | Required | Provider service-account client ID. |
| `api_client_secret` | Required | Private service-account secret. |
| `organization` | Required | NICo organization. |
| `timeout_seconds` | `120` | Overall deadline, 1 to 3600 seconds. |

```yaml
global:
  environment: generic-k8s
  block_on_exit: always
  visualizer:
    enabled: true
tasks:
  register-nico-simulator-site:
    source_path: /srv/nico/source
    site_name: stratum-datacenter
    deployment_id: stratum-datacenter
    protected_site_ids: ["11111111-2222-3333-4444-555555555555"]
    api_base_url: https://nico.example.test
    api_token_url: https://identity.example.test/realms/nico/protocol/openid-connect/token
    api_client_id: simulator-provider
    organization: example-org
workflows:
  register-site:
    - register-nico-simulator-site
```

Supply the secret in private workspace configuration or through
`DANTE_TASKS_REGISTERNICOSIMULATORSITE_APICLIENTSECRET`. Results contain only the site identity, status,
deployment identifier and dry-run flag. They never include registration tokens.
Dry-run uses the client's explicit dry-run path and does not contact either API.
