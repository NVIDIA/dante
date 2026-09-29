<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# NICo UI object links

Use this shared contract in every NICo skill when discussing infrastructure.
Use the user's explicitly selected UI base or the selected connection's verified
`presentation.ui_base_url`. If neither exists, follow the connection guide's bounded
discovery and omit UI links until verified; there is no assumed localhost default.
Keep each deployment's UI base separate from its REST/MCP
endpoints; do not derive a browser URL from an API endpoint or link another
deployment's resources to this demo. Retain the chosen UI base in task context.

## Response contract

Follow [clear responses and resource links](response-presentation.md): put
clickable links to the actual objects under discussion in the response's final
Resources list. This applies to findings, progress, proposed changes, write
results, resumption, and final answers. Use descriptive labels such as
`Instance <name> — NICo UI`; retain IDs in evidence and URLs, and in prose when
needed to distinguish resources. Keep prose and tables free of inline links.

Place relevant official documentation and evidence artifacts in that same list,
with distinct descriptive labels and no duplicate destinations. Preserve the
numbered onboarding step's official destinations and order. For a question,
provide the links in the preceding assistant response's Resources list and keep
the card itself free of URLs, following [interactive choices](interactive-prompts.md).

A returned or read-back ID can support a link while its object is pending. State
the observed status separately: a link, accepted API request, or live UI update
does not establish readiness, boot completion, or successful application health.
An unavailable browser session also does not invalidate independent API evidence;
describe browser access or rendering as unverified when it has not been checked.

## Build a link

Append this fragment to the selected UI base, retaining its trailing slash:

```text
#<perspective>/<page>/<resource-kind>/<encoded-id>?site=<encoded-site-id>
```

Use exact raw IDs from current API evidence or an accepted response, and the
object's observed site. For a Site, its object ID is also its site scope. For
multi-site objects, use a verified member site relevant to the discussion.
Omit `?site=` for an unscoped object. If a site-scoped object's site is unresolved,
use a labeled page fallback until known. Never invent a scope or substitute a
name where the route expects a record ID.

Encode the ID and site ID separately, exactly once. Python
`urllib.parse.quote(raw_id, safe="")` handles slashes, spaces, Unicode, percent
signs, query delimiters, and parentheses safely inside Markdown links. Do not
encode the entire fragment or decode an already literal percent sequence first.
For example, raw `A/12` becomes `A%2F12`; raw `A%2F12` becomes `A%252F12`.
Do not reuse these examples as actual IDs without evidence.

The table gives usual perspectives. The router also accepts `provider`, `tenant`,
and `read-only` for the same page/kind combinations; choose the perspective that
matches the user's role and workflow. A route does not grant access. An explicit
unavailable perspective or mismatched site produces an unavailable view.

## Supported object routes

Append `/<encoded-id>?site=<encoded-site-id>` to each prefix below, omitting the
site query only as described above. Case and singular/plural names matter.

| Object | Fragment prefix | Identity or onboarding context |
| --- | --- | --- |
| Site | `#provider/sites/site` | Site record ID; Step 1 |
| Machine | `#provider/machines/machine` | API Machine ID; Steps 4 and 7 |
| Tenant Account | `#provider/tenants/tenant` | Tenant Account record ID; Step 5 |
| Instance Type | `#provider/tenants/instanceType` | Instance Type ID; Steps 6 and 7 |
| Allocation | `#provider/tenants/allocation` | Allocation ID; Steps 8 and 9 |
| Instance | `#tenant/instances/instance` | Instance ID; Step 13 |
| VPC | `#tenant/network/vpc` | VPC ID; Step 10 |
| Subnet | `#tenant/network/subnet` | Subnet ID; Step 11 |
| VPC Prefix | `#tenant/network/vpcPrefix` | VPC Prefix ID; Step 11 |
| InfiniBand partition | `#tenant/network/infinibandPartition` | Partition ID; optional before Step 10 |
| NVLink logical partition | `#tenant/network/nvLinkLogicalPartition` | Partition ID; optional before Step 10 |
| Operating System | `#tenant/configuration/os` | OS ID; Step 12 |
| SSH key group | `#tenant/configuration/ssh` | SSH key group ID |
| Credential record | `#provider/configuration/credential` | Nonsecret credential record ID |
| Rack overview | `#provider/racks/rack` | Rack record ID |
| Task run overview | `#provider/operations/task` | Task Run ID |
| Repair | `#provider/operations/repair` | Repair record ID |
| Kubernetes component | `#provider/platform/component` | UI component record ID |
| Expected Machine | `#provider/hardware/expectedMachines` | Expected Machine record ID; Step 3 |
| Expected rack | `#provider/hardware/expectedRacks` | Expected rack record ID |
| Expected switch | `#provider/hardware/expectedSwitches` | Expected switch record ID |
| Expected power shelf | `#provider/hardware/expectedPowerShelves` | Expected power shelf record ID |
| Observed hardware rack | `#provider/hardware/racks` | Returned rack ID, possibly `A/12` |
| Observed hardware tray | `#provider/hardware/trays` | Returned tray ID |
| Hardware task | `#provider/hardware/tasks` | Hardware Task ID |
| Hardware task rule | `#provider/hardware/taskRules` | Task Rule ID |
| Hardware task run | `#provider/hardware/taskRuns` | Task Run ID |

Tenant Account links use `account.id`, not `tenantId`. Machine links use
`machine.id`, not its displayed `controllerMachineId`. Expected Machine links
use the expected record's `id`, not the discovered `machineId`; link both when
explaining discovery. Expected racks have a record `id` distinct from `rackId`.
OS records may carry `siteIds` or `siteAssociations`; use the relevant member site.
Observed hardware requires provider access; tenant access to expected equipment
depends on site permissions. Hardware `tasks` uses Task IDs; `operations/task`
and hardware `taskRuns` use Task Run IDs. Choose from the actual API resource.

## Unsupported or not-yet-created objects

Do not fabricate an object route, ID, or successful read. For IP Blocks (Step 2
and the derived tenant block in Step 9), link `#provider/onboarding?site=<site-id>`
with a label such as `Site onboarding`, and the related Allocation when known.
State that IP Blocks have no dedicated detail route. For machine associations
(Step 7), link the actual Machine and Instance Type; no association route exists.

For other unsupported kinds or objects without a returned ID, link a relevant
scoped page, clearly labeled as a page: `#<perspective>/<page>?site=<site-id>`.
Use the encoded site ID. Supported pages are `overview`, `onboarding`, `hardware`,
`platform`, `sites`, `machines`, `racks`, `tenants`, `instances`, `network`,
`operations`, and `configuration`. A hardware collection link can retain its
collection segment while omitting the object ID. These are navigation fallbacks,
not object detail links. Replace them with object links once IDs become known.
Local saved connections, CLI profiles, and credential-source references are not
NICo objects: use a deployment landing/page link if helpful, without inventing
detail routes or placing secrets in URLs.

## Source and verification

Verified on 2026-09-17 against Dante's `src/dsx/nico-ui/routes.js`, matching the
served `http://127.0.0.1:8888/nico-ui/routes.js`; `app.js` (`renderOnboarding`,
`resourceRoute`, and `routeProblem`); and `tests/e2e/hardware-routing.spec.js`.
The rack example is `#provider/hardware/racks/A%2F12?site=<encoded-site-id>`.
Route/parser validation and source inspection are separate from observing an
actual object's detail view. Recheck the selected deployment's router if its UI
version changes or a supported route fails; retain official documentation links.
