<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Inventory and diagnosis

Sources: [resource overview](https://docs.nvidia.com/infra-controller/rest-api-reference/resource-overview),
[REST ingestion troubleshooting](https://docs.nvidia.com/infra-controller/documentation/provisioning-day-0/ingesting-hosts-rest-api),
and [OpenAPI](https://github.com/dsx-ai-factory/infra-controller/blob/main/rest-api/openapi/spec.yaml).
See [source/version notes](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico/references/api.md).

## Teaching observation and failure handling

For “how do I observe my system,” explain the layers: NICo resource state and
history for infrastructure, machine health for hardware, and guest/application
metrics and logs for the workload. Use a small live NICo example if connected;
include other services only when the workload or question involves them. A general
question does not require a full healthcheck or a sweep of every saved service.

For “how do I handle ticketing and failures,” explain a practical incident flow:
identify the affected resource, inspect status/history and relevant dependencies,
collect sanitized evidence for the operator's support channel, then verify recovery.
Use the operator's existing support process for ticket submission and routing;
explain how NICo evidence fits that process. If asked about a particular integration
or service commitment, verify its configured behavior before describing it.
No current incident is required to teach this workflow;
query a relevant resource if its history helps illustrate the process. Keep generic
support advice distinct from product features through the wording, without labeling
every step as an inference. Retry uncertain writes only after reconciling resource
IDs and state; a ticket or accepted request is not proof of recovery.

## Establish scope and evidence

Record effective endpoint, organization, site ID, API version, and observation time.
A provider owns Sites and grants Allocations; tenants receive allocated compute and
network resources. A Tenant Account joins the provider/tenant relationship. VPCs,
instances, and networking must be interpreted within their ownership and site.
An empty tenant list does not establish an empty physical site.

Use the deployed REST schema to select supported filters. Prefer site filtering
and complete pagination over fetching a whole fleet. Current machine-list inputs
include `siteId`, `status`, `hasInstance`, `instanceTypeId`, and `includeMetadata`;
Verify those fields against the deployed schema. Retain IDs when summarizing.

## Tenant visibility and incomplete onboarding

For 403 responses, retain the sanitized API reason, not just the status code.
Distinguish invalid membership/role from a missing Tenant or TenantSite association
using deployment-matched handler/schema evidence. Do not print raw error bodies or
secret-bearing inventory fields such as site registration tokens.

If site-filtered instance listing reports that the tenant is not associated with
the site, inspect the existing Tenant Account and site allocations with read-only
list/detail operations. A Ready account establishes the provider/tenant relationship,
not allocated capacity at each site. In deployments where the first allocation
creates TenantSite, an account with no site allocations can explain this response.
Check relevant instance types and machine associations to locate the first missing
capacity dependency; use the [onboarding gates](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico-onboarding/references/operations.md).
Do not initialize identities or grant privileges as a diagnostic shortcut.

An unfiltered instance list in the same organization can distinguish working tenant
access from the site-filter association failure. Report its actual scope: an empty
org-visible list does not verify access to an unassociated site's instances.
Do not change organizations to evade the failed check. If the reason remains a real
permission failure, retain the coverage gap and continue permitted checks.

## Instance not ready

1. Retrieve the instance, its status history, and timestamps. Preserve REST ID and
   controller ID as separate identifiers.
2. Follow returned references to its site, VPC, network interfaces, operating
   system, allocation/instance type, and machine where permitted. Check which
   dependency is missing or not ready rather than inferring it from one status.
3. Correlate messages and timing. Determine whether the request was accepted,
   synchronized to the site, or progressed further. Report what is observed and
   what remains unverified; a successful create response is not completion.
4. Propose the narrowest next diagnostic. Do not recreate the instance, reset
   hardware, or delete networking as an implicit part of investigation.

## Machine missing or stuck

Distinguish an Expected Machine registration from a discovered/ingested Machine.
If no Machine exists, inspect the expected record, site visibility, and Site
Explorer evidence. If it exists, inspect machine metadata, status history, health
reports, and validation results as relevant. Report readiness and tenant usability
separately; avoid treating inventory counts as immediately allocatable capacity.

For deeper investigation, correlate user-supplied `nico-api` logs or log evidence
exposed by verified REST endpoints using host/DPU BMC IP and time window. Do not confuse REST API service logs with Core `nico-api`
state-handler logs. Consult the
[stuck objects runbook](https://docs.nvidia.com/infra-controller/documentation/operations-day-2/playbooks/stuck-objects/overview-and-general-troubleshooting)
for the observed state rather than improvising recovery commands.

| Observation | Next evidence to collect |
| --- | --- |
| `ConnectionTimeout` | BMC reachability, OOB network, DHCP forwarding |
| `ConnectionRefused` | Whether the target is the BMC Redfish address rather than a DPU admin address |
| `Unauthorized` / `AvoidLockout` | Expected/site credential configuration; avoid repeated failing authentication |
| `MissingCredentials` | Configured credential sources and site credentials |
| `boot_interface_mac_mismatch` | Host boot MAC and discovered DPU pf0 MAC reports |
| `no_dpu_reported_by_host` | Host PCIe inventory and BMC firmware evidence |

These are diagnostic leads from the ingestion guide. Firmware changes, credential
rotation, re-exploration, trust approval, power cycles, and DPU reprovisioning are
separate operations requiring user scope and the applicable runbook.

## REST paths

At the reviewed schema, routes beneath `/v2/org/{org}/nico` include `/metadata`,
`/site`, `/machine`, `/machine/{machineId}`, `/instance/{instanceId}`, and
`/{machine|instance}/{id}/status-history`. Machine health reports use
`/machine/{machineId}/health-report`. Confirm the exact path in deployment-matched
OpenAPI and the saved connection’s API path segment. List pagination uses
endpoint-defined `pageNumber`, `pageSize`, and `orderBy`; do not assume every
endpoint supports every filter or that one response is complete.
