<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# LaunchLayer and VMaaS live reads

Use `scripts/launchlayer_read.py` for LaunchLayer services and
`scripts/vmaas_read.py` for virtual instances and VM images. Both share
`dsx_service_read.py`; neither routes requests through NICo. They reuse the
existing credential acquisition and response redaction primitives. Only Python's
standard library is required.

For ordinary questions with a saved NICo connection and optional services, use
`nico_read.py --connection NAME inspect vms` or `inspect quotas`. These compose
the same service readers, preserve independent service scopes and coverage, and
retain VM conditions and pooled quota arrays in task-specific output. A NICo site
filter does not filter deployment-wide service inventory. Direct service readers
remain available for service-only profiles and exact queries.

## Select and configure services

Use the existing connection manager to list/select a deployment. Resolve an
explicit connection, then the saved default, then the sole connection. An optional
`services` map extends each registry profile. Existing NICo `rest`, `auth`,
and `sites` fields remain unchanged. A service-only profile is valid and needs no
NICo endpoint or credentials. The registry remains version 1.

Each service entry contains:

| Field | Meaning |
| --- | --- |
| `base_url` | Verified service base; HTTPS or an HTTP loopback tunnel |
| `auth` | Its own renewable `token_command` or `kubernetes_client_credentials` source, using the existing connection contract |
| `scope` | `deployment` for operator-wide reads, or `tenant` for routes with a documented organization selector |
| `org` | Organization pinned into documented query selectors and tenant detail paths; required for tenant scope |
| `ca_file` | Optional absolute CA bundle path for the service HTTPS connection; normal certificate verification remains enabled |

`auth: {"type": "none"}` is supported only for explicitly configured HTTP loopback
access to an existing service verified to accept unauthenticated reads. It does
not disable server authentication. Do not infer this setting from an empty schema
security section or reuse NICo credentials without checking the service's access
requirements. Credential source references remain private; tokens are never saved.

Discover the selected deployment's Service/Gateway endpoints and ready backends.
If needed during authorized setup, establish a managed loopback tunnel through
existing SSH/Kubernetes access. Store that tunnel outside the plugin and preserve
its startup dependency. Do not copy historical IPs into unrelated deployments.
Verify resource reads before saving service verification timestamps. Missing or
unavailable services remain explicit coverage limits; setup does not deploy or
repair them. Preserve other registry fields and the default connection.

Example **nonsecret service-only profile**, after verifying the endpoint:

```json
{
  "services": {
    "tenant-mgmt": {
      "base_url": "https://tenant-api.example.test",
      "auth": {"type": "token_command", "command": ["/absolute/credential-helper"]},
      "scope": "tenant",
      "org": "example-tenant"
    }
  }
}
```

Use the connection manager's `add` or `update` with a private profile file.
`update` replaces that named record: preserve all its existing fields. The manager's
`list` and `show` include safe service summaries, omitting credential sources.
Adding only DSX services requires only their own REST endpoints and credentials.

## Agent-side reads

Resolve scripts relative to the loaded plugin root. These are internal reader
examples, not a requirement to give the user commands for ordinary questions.

```sh
python3 scripts/launchlayer_read.py --connection lab --service tenant-mgmt --path /v1/tenants/example-tenant
python3 scripts/launchlayer_read.py --connection lab --service settings --path /v1/settings/instance-types --all
python3 scripts/launchlayer_read.py --connection lab --service compute-api --path /v1/requests --all
python3 scripts/vmaas_read.py --connection lab --service compute-provisioning --path /v1/virtual-instances --all
python3 scripts/vmaas_read.py --connection lab --service vm-images --path /v1/vm-images --all
```

`--list-paths --service NAME` lists supported routes and query contracts without
connecting. `--query` accepts a JSON object of those parameters. Unknown routes,
query names, types, and organization overrides are rejected before an HTTP read.
The entrypoints expose GET only. LaunchLayer covers compute-api, VPC,
compute-provisioning, inventory, tenant management, settings, events, and event
monitor. VMaaS exposes virtual instances/status on shared compute-provisioning,
plus the separate VM image service. Use LaunchLayer for VM-related compute
requests, settings, and VPCs. Do not configure a duplicate provisioning endpoint.

The reviewed route/query catalog is `scripts/dsx_read_routes.json`, derived from
selected GET operations in the bundled schemas. Changes require review against
paths, parameter models, and response envelopes; runtime schemas do not
implicitly enlarge the allowlist. The catalog excludes mutations and internal
VPC status routes. Only metering uses pagination in this subset (`page`, `limit`,
`total`); other collections are unpaginated under the bundled contracts. The observed
metering service returns `vm_metering: null` for zero results; the reader accepts
this only with an integer `total: 0` and records that compatibility note.

`--all` follows metering pages within 20 pages and 10,000 items, detects changed
counts and repeated records, and retains partial results on failure. Other reads
use one request. Requests have a 20-second timeout and a 16 MiB response bound.
Output includes service identity, observation time, scope, pages, coverage, and
redacted data or failures. Incomplete reads cannot establish absence. HTTP errors,
missing connections, incompatible response shapes, and unavailable services must
remain visible when they limit the requested answer. State their practical effect
once; do not append an inventory of unrelated access gaps to a how-to. An empty successful collection is distinct from a
failed read. Contract matching is limited to the bundled snapshot; a responding
service does not establish a matching release.

Tenant scope allows only routes with a documented org query or the matching
tenant detail path. It rejects global inventory, settings, and unscoped object
lookups. Deployment scope explicitly permits operator-wide reads. A client-side
selector is not server-side authorization; use appropriately scoped credentials.

These readers establish REST observations. They do not inspect Kubernetes
controllers, prove guest boot, test quota enforcement, or create resources. When the user requests a readiness assessment that REST cannot establish, explain
the specific missing check or use separately authorized Kubernetes reads outside
a benchmark restricted to these readers. A how-to about configuring a quota does
not need a controller-readiness disclaimer: describe the observed value as a saved
limit, not proof of enforcement.
