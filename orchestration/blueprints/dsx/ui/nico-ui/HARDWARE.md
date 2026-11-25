<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Hardware inventory and lifecycle

The hardware sections within **Infrastructure** use the existing versioned NICo REST API.
Requests are relative to `/v2/org/{org}/nico/` through the configured REST
proxy. RMS is one configurable backend of NICo Core. No RMS endpoint, database, browser
credential store, or additional DANTE proxy is involved.

The implemented contracts were reviewed against the local `infra-controller`
source at `b8625464a`. Endpoint errors from a deployment running a different
version remain visible; a missing endpoint is not treated as empty inventory.

## Resources

The workspace groups resources under **Machines**, **Racks & equipment**,
**Operations**, and **Registrations**. Machines includes expected records before
discovery and reconciles them with discovered hosts. Registrations retains the
full expected inventory editor and batch actions. Each group has resource tabs with keyboard
arrow navigation. Record names open a detail drawer; edits and hardware actions
open a focused dialog with a fixed action bar. Escape closes the active dialog
and restores focus. Close the dialog before changing sites or resources.

Machine, rack, and tray rows also offer **View summary** in a dedicated column.
Summaries use grouped label/value cards, with firmware and power first. Rack
summaries show the distinct firmware versions returned on their components and
individual component cards linking to tray details. A missing rack-wide version
stays Not reported even when its components report versions. Rack and tray
summaries load the canonical detail endpoint and retain the expandable JSON
response below the cards and operations. Registration summaries describe expected
hardware without implying that it has been discovered.

Inventory forms group identity and placement fields, with optional credentials
and advanced settings in expandable sections. Bulk actions and NVLink-domain
operations are in **More actions**. Destructive confirmations show the affected
site and use a distinct danger button. Unrelated service failures remain
available under **Other service issues**.

| Tab | REST collection | Supported workflows |
| --- | --- | --- |
| Expected racks | `expected-rack` | Create, list, detail, patch, delete; replace all with PUT; delete all with `DELETE expected-rack/all?siteId=...` |
| Expected machines | `expected-machine` | Create, list, detail, patch, delete; batch POST/PATCH at `expected-machine/batch` |
| Expected switches | `expected-switch` | Create, list, detail, patch, delete |
| Expected power shelves | `expected-power-shelf` | Create, list, detail, patch, delete |
| Observed racks | `rack` | List/detail with components, inventory validation, power, firmware, bring-up, associated tasks |
| Observed trays | `tray` | List/detail, inventory validation, power, firmware, associated tasks |
| Tasks | `task` | List, detail with execution report, cancel |
| Task runs | `task/run` | List/detail with statistics, create firmware run, targets, pause, resume, advance, cancel |
| Task rules | `task/rule` | Create, list, detail, patch, delete |

Expected inventory expresses what the operator intends to install. Discovered
racks and trays describe hardware NICo actually observes. Deleting an expected
record does not power off or decommission the observed device. Expected-rack
record UUIDs and physical `rackId` strings are separate identities. Rack
operation routes use the physical external rack ID, encoded as a path segment.

Use **Equipment in this rack** on an expected rack to inspect registered
machines, switches and power shelves. Use **Observed rack** to inspect its
actual components. The observed-rack detail links back to expected inventory
and into individual tray details. **Validation** displays NICo's comparison,
including missing, unexpected, matching and mismatched components and field
values. The UI does not infer successful discovery from registration.

## RMS integration indicators

The small **RMS integration** disclosure explains RMS's role and links to the
relevant documentation. It appears on observed rack/tray lists and details,
power and firmware dialogs (including batch and NVLink-domain actions), and
firmware-run creation. **RMS setup** beside the rack profile in details and forms
links to backend configuration. The form explains how RMS-backed operations use
a matching site-configured rack profile.

These indicators describe an integration, not verified resource ownership.
Expected inventory belongs to NICo Core; observed inventory, tasks, runs and
rules are exposed through NICo Flow. Core can use RMS or another configured
backend for hardware management. NICo REST does not report the selected backend,
so the UI cannot identify a particular record as RMS-managed. The indicators
do not mark bring-up, tasks or rules as native RMS resources.

| Topic | Official documentation |
| --- | --- |
| RMS inventory | [Inventory operations](https://docs.nvidia.com/rms/documentation/operations/inventory/) |
| RMS power operations | [Power control](https://docs.nvidia.com/rms/documentation/operations/power-control/) |
| RMS firmware operations | [Firmware operations](https://docs.nvidia.com/rms/documentation/operations/firmware/) |
| NICo backend selection and rack profiles | [Component Manager RMS Backends](https://docs.nvidia.com/infra-controller/documentation/configuration-day-1/component-manager-rms-backends) |
| Firmware through NICo | [Rack and Tray Firmware Updates](https://docs.nvidia.com/infra-controller/documentation/operations-day-2/firmware-updates/rack-and-tray-firmware-updates) |

RMS documentation describes the underlying service. UI actions continue to use
NICo REST, whose request shapes and supported operations can differ.

## Authorization and loading

Expected inventory supports provider readers and administrators at their own
sites. A tenant administrator can access expected inventory when the loaded
Ready Tenant Account enables targeted instance creation for that exact site.
Provider viewers get reads only. Create and rack replacement require a
Registered site. NICo remains authoritative for every access and mutation.
Observed hardware and Flow operations require Provider Admin access to an owned
site with Flow enabled. A missing capability is not interpreted as enabled.

Collections load on demand for the active tab and site, using `X-Pagination`.
Later-page failures retain completed pages and identify the failed page.
Unavailable, partial and successful-empty states are distinct. Bulk writes and
creation require a complete loaded collection. Cross-site records and mismatched
detail identities fail closed. A 403 disables further writes to that resource
in the current authorization/site context. Navigation invalidates pending
reads and polling; site/perspective navigation waits for an active write.

## Expected-inventory fields

The site is supplied from the active context. Creates include `siteId`; single
PATCH bodies omit it. Edits send changed fields only. Empty JSON arrays/objects
explicitly replace corresponding values. Blank credential inputs preserve
existing values. Null is not offered as an invented clear operation. Credentials
are not prefilled, displayed in response previews, or persisted by the UI.

| Fields | Applies to | Input / semantics |
| --- | --- | --- |
| `rackId` | All four | Required for racks; optional placement on other equipment. Immutable on expected-rack PATCH |
| `rackProfileId` | Racks | Required existing site-configured profile ID; no REST profile catalog exists |
| `bmcMacAddress` | Machines, switches, shelves | Required management MAC |
| `defaultBmcUsername`, `defaultBmcPassword` | Machines, switches, shelves | Optional bootstrap credentials; blank preserves |
| `chassisSerialNumber` | Machines | Required chassis serial |
| `switchSerialNumber` | Switches | Required switch serial |
| `shelfSerialNumber` | Power shelves | Required shelf serial |
| `bmcIpAddress` | Machines, switches, shelves | Optional IPv4/IPv6 address |
| `slotId`, `trayIdx`, `hostId` | Machines, switches, shelves | Optional integer placement; zero is preserved |
| `manufacturer`, `model` | Machines, switches, shelves | Optional equipment metadata |
| `name`, `description` | All four | Optional human-readable metadata |
| `labels` | All four | JSON object with string values; `{}` clears labels |
| `fallbackDPUSerialNumbers` | Machines | JSON string array; `[]` clears |
| `skuId` | Machines | Optional SKU UUID |
| `isDpfEnabled` | Machines | Optional true/false; unset preserves/defaults |
| `hostLifecycleProfile` | Machines | JSON object with `disableLockdown` boolean |
| `nvOsUsername`, `nvOsPassword` | Switches | Optional NVOS credentials |
| `nvosMacAddresses` | Switches | JSON array of unique MAC addresses |

### Example: register a rack and switch

1. Select the intended site, open Hardware → Expected racks, and choose Create.
2. Set Rack ID to `A12`, Rack profile ID to an existing profile such as `gb300`,
   and optionally set labels to `{"location.room":"A"}`. Save and verify read-back.
3. Open Expected switches and create a switch with serial `SW001`, BMC MAC
   `02:00:00:00:00:01`, Rack ID `A12`, and the intended slot/tray indices.
4. Inspect the rack's expected equipment, then its observed components and
   validation results after NICo discovers the device.

### Batch machines and rack replacement

Machine batches accept a JSON array of 1–100 request objects. Batch create adds
the active `siteId` to every record. Batch updates require unique record IDs
from the loaded site inventory; every row must supply the same field set,
except `bmcIpAddress`. Example update input:

```json
[
  {"id":"00000000-0000-4000-8000-000000000001","labels":{"maintenance":"scheduled"}},
  {"id":"00000000-0000-4000-8000-000000000002","labels":{"maintenance":"scheduled"}}
]
```

Use actual IDs from the selected site's inventory. Rack replace-all wraps the
array as `{siteId, expectedRacks}` and replaces the entire site's expected-rack
inventory. The confirmation identifies the site. An empty array intentionally
removes all expected racks. Delete-all sends `siteId` in the query. These
workflows refresh inventory and check the returned records; acceptance and
verification failure are reported separately to avoid accidental resubmission.

## Hardware operations

| Input | Operations | Meaning |
| --- | --- | --- |
| `siteId` | All | Active site, supplied by the UI |
| `state` | Power | `on`, `off`, `cycle`, `forceoff`, `forcecycle` |
| `version` | Firmware | Optional target version; required when tray targets are specified |
| `authenticationData` | Rack/tray firmware | JSON `{ "shared": "credential" }` or `{ "perComponent": { "compute": "...", "nvswitch": "...", "powershelf": "..." } }`; exactly one representation |
| `targets` | Tray firmware | Optional JSON array of firmware sub-parts; names are validated by Flow |
| `description` | Bring-up | Optional operation description |
| `ruleId` | Power, firmware, bring-up | Optional site-local operation rule UUID |
| `overrideReadinessCheck` | Power, firmware, bring-up | Explicit true/false readiness override; unset uses NICo's default |
| `domainIds` | NVLink-domain power/firmware | Explicit JSON array of domain IDs observed on loaded racks/trays |

Single-rack and tray actions operate on the selected record. Checkbox selections
use batch endpoints with explicit filters. Tray batches use `filter.ids`;
rack batches use `filter.names`, requiring unique non-empty names. The UI never
submits an empty batch filter, which would otherwise target the entire site.
Domain actions use `domain/nvlink/power` and `domain/nvlink/firmware`; there is
no invented domain CRUD or firmware-catalog inventory.

Power, firmware and bring-up return `taskIds`. Each returned task is polled
independently. Failed tasks display their message and detailed execution
report. Missing IDs or failed observations never imply hardware completion.
Polling is bounded to 60 retries at three-second intervals, stops on terminal
states or observation errors, and can be resumed with Refresh progress.
Polling does not overwrite an open editor. Tasks support cancellation; the UI
rechecks detail before offering a state-changing control.

## Firmware task runs

The current Task Run REST create contract supports firmware only. It targets
site-wide candidate racks, optionally narrowed by a percentage cohort. It does
not accept the rack checkbox selection as a run target list.

| Input | Meaning |
| --- | --- |
| `name`, `description` | Required name and optional description |
| `version` | Required firmware version; projected to `operation.firmware.version` |
| `selector` | Optional `{"percentage":{"percent":10,"seed":"canary"}}`; omit for all candidate racks |
| `options.maxConcurrentTargets` | Required positive integer |
| `options.safetyPolicy` | Optional `gates` array of `failureRate` or `failureCount` objects with `scope` and threshold |
| `options.conflictPolicy` | Optional `retry` with `retryTimeout`, `initialRetryDelay`, `maxRetryDelay` duration strings |
| `options.orderingPolicy` | Optional `random` object with `seed` |
| `options.phasePolicy` | Optional `equal.phaseCount`, `percentage.phases`, or `count.phases`; `autoAdvance` controls phase gates |
| `ruleId`, `subTargets`, `overrideReadinessCheck` | Projected into `operation.firmware` |
| `excludeRunIds` | Prior run UUIDs projected to `operation.excludeRunIds` |
| `expectedPhaseIndex` | Optional next-phase guard on advance |
| `reason` | Optional cancellation reason |

The standard form provides percentage, cohort seed, concurrency, phase count,
and automatic-advancement controls. Defaults target all candidate racks, allow
one concurrent target, and use two phases with manual advancement. For example,
set **Candidate racks (%)** to `10` and **Cohort seed** to `canary` for a ten
percent cohort. **Advanced JSON settings** permits selector and execution-option
overrides; each override replaces the corresponding standard controls.

The default controls produce these execution options:

```json
{
  "maxConcurrentTargets": 1,
  "phasePolicy": {"equal":{"phaseCount":2},"autoAdvance":false}
}
```

Run detail loads statistics and offers target inspection across current and
completed phases. A phase gate offers Advance; an operator/safety pause offers
Resume. Pending/running runs offer Pause and Cancel. Terminal states offer no
lifecycle mutations. API state conflicts remain visible.

## Task rules

| Input | Meaning |
| --- | --- |
| `siteId` | Active site in create/update bodies and detail/delete queries |
| `name`, `description` | Name required on create; optional description |
| `operationType` | `PowerControl` or `FirmwareControl`; immutable on update |
| `operationCode` | Required site-supported operation code; immutable on update |
| `ruleDefinition.version` | Rule format version supported by the site's Flow service |
| `ruleDefinition.steps` | Array of sequence steps |
| Step fields | `componentType`, `stage`, `maxParallel`, `timeout`, `retry`, `preOperation`, `mainOperation`, `postOperation`, `delayAfter` |
| Action fields | `name`, `timeout`, `pollInterval`, `parameters` |
| Retry fields | `maxAttempts`, `initialInterval`, `backoffCoefficient`, `maxInterval` |

Flow validates rule semantics. `isDefault` is read-only; setting a default rule
is not exposed by this REST CRUD API.

## Verification

Run the client/model tests, hardware browser tests, and existing UI regressions:

```bash
npm run check
npm test
npm run test:e2e
npm run build -- --embed
```

The deterministic browser fixture exercises REST contracts, permissions,
request/read-back behavior, and asynchronous state handling. It does not execute
physical power or firmware operations. The opt-in live tests are separate.
