<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# NICo UI incubator

This independently buildable UI is incubated in DANTE for deployment convenience. Its source, API clients, tests, and generated static artifact remain isolated so the directory can move to a dedicated repository later without changing the NICo API contract.

## Data boundaries

- Hardware, sites, racks, machines, DPUs, firmware, tenants, IP Blocks, networking, allocations, instances, and lifecycle operations use the versioned NICo REST API exclusively.
- The browser never reads PostgreSQL and live mode has no database or static-fixture fallback.
- Kubernetes workload and pod status is the sole separate data source. DANTE exposes a read-only, path-restricted proxy to the Kubernetes API.
- `mock-data.js` is loaded only when `config.js` explicitly selects `dataMode: "mock"` for local UI development.

The API clients are separated under `api/`. `adapters/view-models.js` converts canonical NICo and Kubernetes responses into presentation models; it does not persist or invent backend state.

The first render waits for authorized NICo inventory. Audit history and
Kubernetes workload status load afterward in the background, with explicit
loading and failure states on their pages. Inventory refreshes do not wait for
audit pagination or start a duplicate audit request while one is pending.
Background results preserve open onboarding forms; audit results from an old
authorization context are discarded.

The Machine association dialog offers the authorized Ready instance types at
the active site. Onboarding requires a choice when multiple types are available;
opening from a type's detail selects that type. Changing the target clears the
machine selection and fetches its current associations before offering eligible
machines. Each submission associates the selected batch with one instance type.

### Official documentation links

The global Help control, major page headers, resource detail drawers, mutation
dialogs, and every guided-onboarding step link to the canonical NVIDIA Infra
Controller documentation at `https://docs.nvidia.com/infra-controller`.
Destinations are selected from the fixed registry in `app.js`; they are never
derived from API data or runtime configuration. Links open in a new tab with
opener and referrer isolation. Page and drawer links use durable guide or API
resource pages, while onboarding cards use the most relevant lifecycle section
and exact create-operation reference.

Collection requests follow the NICo `X-Pagination` response header until every
page is loaded. If a later page or a separate collection fails, records already
returned remain visible and the page identifies the failed resource, site, HTTP
status, and unavailable page. A successful empty response stays empty; live
mode never substitutes fixture data. A successful response with a malformed
collection shape is reported as unavailable instead of being treated as an
empty collection. A 100-page per-collection safety limit also terminates a
nonconforming endpoint that returns endless unique full pages without
pagination metadata; completed pages remain visible as a partial collection.
Inventory reads without a caller-owned cancellation signal time out after 30
seconds, so an unavailable site cannot indefinitely block the dashboard. The
client's `readTimeoutMs` option can adjust that bound. Explicitly cancellable
watches retain their original signal and lifetime; mutation requests retain
their existing behavior.

Collection counts use three distinct states: an exact `0` means the API
successfully returned an empty collection, `—` means the first request failed
before any records were available, and `N+` means `N` records were returned
before a later page failed. Site-scoped warnings also retain the overall
failure count so switching sites does not hide failures from another site.

Guided onboarding's **Create prerequisites** action accepts unassigned Ready or
Reset machines that NICo reports as usable by tenants, even when optional health
reports are absent. Missing health stays Unknown in the UI; explicit health alerts,
degraded state, and an explicit NICo "not usable" result still block hardware selection.
Without tenant-usability confirmation, a healthy report is still required.
An explicitly returned empty capability list is valid and creates an Instance Type
without capability constraints. Prerequisite setup never launches an Instance;
launch remains a separate action validated by NICo.

The active-site selector scopes machines, racks, instances, networks, task
runs, audit activity, operating systems, and SSH key groups using their
canonical site fields and associations. Records without site provenance are
not attributed to every site. Machine allocation is derived from the machine's
own `instanceId` and `tenantId`, with the separate instance collection used only
to supplement missing relationships. Tenant-perspective Instance Type capacity
uses canonical NICo `allocationStats`; the tenant-only query is omitted for a
provider-only session, and a dual-role provider perspective does not display
the current Tenant's statistics. Provider capacity is labeled and derived from
provider-authorized Machine inventory. API capacity labels preserve the
contract's distinction between machines assigned to an instance type, machines
allocated to tenants, machines in use, and the maximum allocatable to one
tenant.

Task-run summaries contribute to Overview activity. Task management and firmware
run details are available under Infrastructure → Operations. The standalone Operations
page and its task-run and repair detail routes have been removed.

The NICo REST contract does not expose credential inventory. The Configuration
page reports that limitation explicitly rather than presenting a successful
empty collection or a non-functional inventory action. Credential mutation and
rotation-convergence endpoints are not represented as credential-list data.

### Release an instance for another demo

In Tenant admin view, each eligible Instance row has a red trash-can **Delete** button. Its
confirmation names the Instance and sends only `DELETE /instance/{id}`, without
repair-tenant or cascade options, matching the DSX demo's default undo flow.
Cancel sends no mutation. The existing detail drawer retains advanced termination
options. Both paths respect tenant ownership and disable deletion while the
Instance is terminating or a mutation is being tracked.

Deletion preserves the tenant relationship, compute/network Allocations, VPC,
address space, OS definition, fabric resources, and Machine/type associations.
It ends the workload and does not guarantee preservation of the guest's disks.
The UI tracks `Terminating` until canonical detail and inventory confirm removal;
Instance removal alone does not establish Machine readiness. Before another launch,
verify that the Machine is Ready/Reset with no Instance or Tenant assignment and
that the retained onboarding prerequisites are ready.

### Copy an instance SSH command

Ready instances in Tenant view can display **Copy SSH** beside Delete. Paste the
copied command into your own terminal. If clipboard access is unavailable, the
UI opens a selectable command for manual copying. DANTE does not open an SSH
connection or store guest credentials for this feature.

Configure one connection profile per NICo site in the deployment's workspace
YAML. Each command is generated from the current instance's machine association
and that machine's live Expected Machine registration name. There are no stored
VM names, machine IDs, instance IDs, tenant IDs, or per-instance commands.
Registration names must match the names accepted by that deployment's `vm shell`
helper. Guest hostnames and instance display names are not used as VM names.
Missing or ambiguous registration links disable the action instead of guessing.

```yaml
global:
  block_on_exit: always
  visualizer:
    enabled: true
    host: 127.0.0.1
    port: 8888
    nico_ui:
      enabled: true
      ssh_access:
        site-id-from-nico:
          host: operator@demo-host.example.com
          vm_command: /opt/demo/vm
          proxy_jump: operator@bastion.example.com
```

For a registered machine named `training-node-7`, this profile produces:

```sh
ssh -t -J operator@bastion.example.com operator@demo-host.example.com '/opt/demo/vm shell training-node-7'
```

| Parameter | Required | Meaning |
| --- | --- | --- |
| `nico_ui.ssh_access` | No | Connection profiles keyed by NICo site ID; defaults to none. |
| `ssh_access.<site-id>.host` | Yes | SSH destination, as `user@host` or an alias in the user's SSH config. |
| `ssh_access.<site-id>.vm_command` | No | Remote VM helper executable path; defaults to `vm` from PATH. It must support `shell <registered-machine-name>`. |
| `ssh_access.<site-id>.proxy_jump` | No | SSH jump host or comma-separated chain, passed to `ssh -J`. |

When retargeting the UI, update the deployment's SSH connection profile along
with its NICo connection. NICo supplies machine associations and registration
names, but does not expose the hypervisor's SSH login or helper installation
path. A profile for one site is never reused for another site automatically.
New or renamed registrations and replacement instances are resolved from the
refreshed inventory without editing the profile.

Connection profiles are public browser configuration, not an access-control
mechanism. Use your terminal's SSH configuration or agent for authentication;
never put passwords, tokens or private keys in a profile. Standalone deployments
can set the equivalent `sshAccess` map in `config.js`, with `host`, `vmCommand`
and `proxyJump` fields. Names and paths are shell-quoted for both SSH hops.

### Network and fabric contract

Tenant administrators can create, inspect, update, and delete VPCs from the
active site and tenant context. The UI also exposes NICo's one-way non-FNN to
FNN conversion for eligible VPCs. Address-space creation selects
the API resource from the VPC's virtualization type: Ethernet virtualizer VPCs
use the classic `Subnet` API with one required tenant IPv4 block and a `/8`–`/30`
prefix, while FNN VPCs use the `VpcPrefix` API with one tenant IP block and a
`/8`–`/31` prefix. The current REST contract rejects IPv6 Subnet creation. Both
kinds support list, detail, update, and delete workflows. Legacy VPC responses
that omit the virtualization type use NICo's classic Subnet path. FNN routing-profile
choices use the deployed REST request enum (`internal`, `external`, and
`privileged-internal`) and are enabled only when targeted instance creation is
effective for the tenant and site; omission lets NICo apply the site's default.
The deployed API has no routing-profile inventory endpoint, so the UI does not
invent or call one. VPC network-security-group choices come from the live
tenant/site inventory and include only `Ready` groups.

InfiniBand partitions and NVLink logical partitions support the CRUD operations
provided by NICo. Instance detail loads the canonical nested InfiniBand and
NVLink interface collections, so partition, logical-partition, observed-domain,
device, and Instance associations remain visible. Interface attachment and
replacement continue to use the canonical Instance create/update request
arrays. The UI validates currently supported physical-only InfiniBand requests,
Ready same-site partition membership, loaded Machine/Instance Type device,
vendor, count, and inactive-device constraints, and NICo's `0`–`3` NVLink index
contract before submission. Explicit NVLink subsets may use a VPC's default
partition; a blank request lets NICo generate the full default association.
NICo does not expose standalone NVLink-domain CRUD, so observed domain IDs are
presented as associations rather than invented editable resources.

The deployed NICo Instance handler currently accepts fabric replacement arrays
that omit only existing InfiniBand/NVLink rows but does not remove those rows;
this includes empty detach arrays. It also ignores InfiniBand vendor-only edits
when the interface identity is unchanged. The UI blocks those false-success
paths. Interfaces already reported as `Deleting` remain visible as transitional
state, but are excluded from editable replacement payloads so an unrelated
Instance update cannot recreate them. This means an in-use VPC default NVLink
partition cannot be changed until the server-side detach defect is fixed; the
UI reports that constraint instead of pretending the operation converged.

Mutation controls fail closed against the loaded API inventory. They require
the active tenant and exact `Registered` site scope where NICo requires it,
applicable site capabilities, and known eligible VPCs, tenant IP blocks, or
logical partitions. The UI blocks VPC
conversion and deletion, address-space deletion, and fabric-partition deletion
when complete loaded topology shows conflicting child resources or
associations. It also prevents replacing an in-use VPC default NVLink partition.
NICo remains authoritative and its validation or conflict response
is shown after submission. The current API has no separate topology-preflight
endpoint, so the UI does not claim that its client-side inventory checks replace
server validation.

VPC, Subnet, VPC Prefix, InfiniBand partition, and NVLink logical-partition
mutations do not return Task or Task Run IDs in the current contract. After a
successful mutation, the UI refreshes the relevant collection and polls the
canonical resource detail until `Ready` or `Error`; deletion converges only
after the detail endpoint returns `404`. The default provider polling window is
long enough for NICo Core's address-drain period plus REST inventory
publication. These state transitions originate in NICo and reconcile through
its network and fabric integrations.

Kubernetes controller kinds and Pods are collected independently. Successful
controller results remain visible when another Kubernetes kind fails, and Pod
restart counts are shown as unavailable when the Pod collection fails. A NICo
organization-context failure does not hide independently collected Kubernetes
health.

## Build and test

```bash
npm run check
npm test
npm run build
```

### Browser end-to-end tests

The Playwright suite runs the built browser application in live-data mode while
intercepting the NICo REST boundary with a stateful, deterministic API. The CRUD
workflows exercise requests through the web UI. A separate contract case sends
deliberately invalid requests through the browser's configured NICo client to
ensure the fixture rejects noncanonical payloads. The suite verifies request
payloads, canonical collection refresh after mutations, provider/tenant
capability differences, cross-tenant 403 non-disclosure, totals,
related-resource navigation, status history, and instance polling through
`Ready`/`Error`. Tenant Accounts, Allocations, Instance Types, machine
associations, and Instances are all exercised through asynchronous canonical
detail convergence; deletion is not considered complete until the detail API
returns `404`.

Network coverage exercises VPC create/update/delete and non-FNN-to-FNN
conversion, chooses classic Subnet or FNN VPC Prefix requests
from the selected VPC, and covers InfiniBand and NVLink logical-partition CRUD.
The deterministic API models asynchronous resource status and association
conflicts, allowing Playwright to verify loaded-topology safety gates, canonical
payloads, collection refresh, terminal `Ready`/`Error` detail, and deletion by
`404` without fabricating Task IDs or standalone NVLink-domain endpoints.

The guided onboarding test reconstructs the dependency order documented by
infra-controller's REST getting-started guide and OpenAPI contract. It begins
with a deployment-registered Site, waits for an automatic provider root IP Block
from Site fabric-prefix inventory, creates an Expected Machine, observes controller-owned Machine discovery, completes the
provider-to-tenant capacity handoff through a dual-role API identity in one
organization, and then creates the VPC, address space, tenant OS, and an Instance. Expected Machine
detail is polled until it links a Ready or Reset Machine. Credentials are
treated as write-only, and the UI identifies measured-boot approval and
physical reconciliation as out-of-band controller work rather than simulated
UI mutations. Site operators configure fabric prefixes for the network overlays;
NICo creates the provider root IP Blocks automatically. A phone-home-enabled Instance finishes
at top-level `Ready`; successful boot is shown separately as a `BootCompleted`
status-history event.

The **Associate machines** dialog uses searchable checkbox rows instead of a
native multi-select. Rows show the Expected Machine name when available, serial,
BMC IP, placement, status and a single machine ID. Search preserves checked
machines, and the selection summary identifies selections outside the current
filter. **Select shown** only selects visible rows; **Clear selection** clears
all rows. Empty or unavailable inventory keeps submission disabled. The existing
Site, readiness and association checks still apply, and NICo validates the
Instance Type's capability requirements on submission.

The **Live machine discovery** panel on onboarding automatically watches each
visible Expected Machine, including declarations that existed before the page
was opened. Every three seconds it reads the Expected Machine detail, then its
linked Machine detail. It shows the current link, Machine status, health alerts,
last successful check and the last twelve observed changes. Provider watches request Machine metadata and explain the current lifecycle
step, including waiting for a fresh Scout report or for reboot confirmation.
State history supplies the latest matching controller message. Technical IDs
and recent changes stay in an expandable section that remains open across
polls. Unchanged observations update the check time without rebuilding the page. A matching Machine
at the same Site reaching `Ready` or `Reset` verifies discovery; this does not
verify a tenant OS boot. Detail responses update the UI directly without
reloading audit history. Transient errors are shown and retried; authorization
or mismatched identity/Site responses stop the watch. Each cycle has a 15-second
request deadline. Watches pause after 240 checks unless resumed. **Pause watch**
cancels pending requests; leaving the page or scope stops its watch, and
returning starts fresh checks. Watches and observations are not stored in
browser storage. **Check again** rechecks a completed discovery.

A trusted development deployment can make its prepared machine part of the UI.
Set `global.visualizer.nico_ui.prepared_machine_file` to an absolute server-local
JSON path, with `data_mode: live` and `development_auth.enabled: true`. Opening
**Add expected machine** then loads the draft automatically; review and submit
are still required. **Reload prepared machine** rereads the file. The file and
its credentials stay out of the static bundle and `config.js`. The dedicated
same-origin endpoint reads it on demand with `Cache-Control: no-store`; it is
available to users who can reach this trusted development UI, so use disposable
lab credentials and protect access to the Visualizer. The option is disabled by
default and rejected outside development-auth live mode. The same configuration
works on Mac and Linux. Keep the server-local file private (for example, mode
`0600`); it is not part of the source repository.

The **Add expected machine** dialog accepts a local prepared JSON file through
**Load prepared machine**. Loading fills an editable draft and makes no API
mutation. Review the Site, BMC details and provisioning mode before submitting.
The file must contain one create-request object with `bmcMacAddress`,
`chassisSerialNumber`, and an explicit boolean `isDpfEnabled`. `siteId` is
optional and defaults to the selected authorized Site. Other supported fields
are `name`, `bmcIpAddress`, `defaultBmcUsername`, `defaultBmcPassword`, `rackId`,
`skuId`, `manufacturer`, `model`, `fallbackDPUSerialNumbers` (string array),
`labels` (string-valued object), and `hostLifecycleProfile.disableLockdown`
(boolean). Response-only and unknown fields are rejected. Files are limited
to 64 KiB. For example:

```json
{
  "name": "prepared-host",
  "bmcMacAddress": "02:00:00:03:00:04",
  "chassisSerialNumber": "HOST-001",
  "isDpfEnabled": false,
  "fallbackDPUSerialNumbers": ["DPU-001"]
}
```

Credentials may be omitted and entered in the form. Imported credentials remain
only in the current dialog until submission or cancellation; they are not saved
in browser storage. The original local JSON file remains on disk. Loading another
file replaces the draft, clearing omitted credentials and optional fields.

```bash
npm ci
npm run test:e2e:install
npm run test:e2e
```

Failure artifacts are written to `test-results/`, and the HTML report is
written to `playwright-report/`. Both directories are ignored by Git.

Record the guided network/fabric feature walkthrough with the deterministic
NICo API fixture:

```bash
npm run demo:network
```

The resulting `artifacts/nico-network-crud-demo.webm` is ignored by Git. Its
opening disclosure distinguishes fixture-backed UI coverage from the separate
opt-in live NICo REST reconciliation test; it is not evidence of physical
fabric programming or, by itself, of a Kubernetes deployment.

Record the slower, end-to-end onboarding walkthrough:

```bash
npm run demo:onboarding
```

The walkthrough creates every resource in the reconstructed core flow without
deleting it: provider IP Block, Expected Machine and discovered Machine, Tenant
Account, Instance Type and Machine association, compute and network
Allocations, derived tenant IP Block, FNN and Ethernet-virtualizer VPCs, a VPC Prefix and Subnet, raw-iPXE Operating System,
and a Ready Instance. It writes
`artifacts/nico-onboarding-walkthrough.webm`, holds each chapter long enough for
review, and keeps a persistent fixture disclosure visible. The fixture proves
the browser workflow, same-organization dual-role perspective handoff,
and REST payload order; it does not claim live hardware, network, measured-boot,
or fabric reconciliation.

For a broadly compatible H.264 copy with browser-friendly fast start:

```bash
ffmpeg -y -i artifacts/nico-onboarding-walkthrough.webm \
  -c:v libx264 -pix_fmt yuv420p -movflags +faststart -an \
  artifacts/nico-onboarding-walkthrough.mp4
```

Record the hardware inventory and operations walkthrough:

```bash
npm run demo:hardware
```

The recording is saved to `artifacts/nico-hardware-demo.webm` (ignored by Git).
It covers expected inventory CRUD, observed equipment and validation, power and
firmware operations, task cancellation, phased firmware runs, and task rules.
Chapter captions identify the simulated REST fixture throughout; no live
hardware operations are performed. Only successful runs publish the recording.

The same selectors can validate a NICo UI served by a DANTE Visualizer and
backed by the NICo configuration running in Kubernetes. Point the read-only
live profile at the complete `/nico-ui/` URL. Supply a JWT only when the
deployment does not use DANTE development authentication.

```bash
NICO_UI_E2E_BASE_URL=http://127.0.0.1:8888/nico-ui/ \
NICO_UI_E2E_TOKEN="YOUR_SHORT_LIVED_JWT" \
npm run test:e2e:live
```

Set `NICO_UI_E2E_EXPECTED_ROLE` to `Provider admin` or `Tenant admin` to assert
the deployed authorization context. A tenant run can also set
`NICO_UI_E2E_FORBIDDEN_INSTANCE_ID` to a known instance owned by another tenant;
the test requires both inventory non-disclosure and a direct 403 or 404 from
the browser's authorized API session.

Live mutations are fail-closed and skipped unless
`NICO_UI_E2E_ALLOW_MUTATIONS=1` is set. Use only a disposable test tenant and
unassigned machine. The suite creates uniquely prefixed resources, verifies
them through refreshed UI inventory, and performs cleanup through the same UI.
An interrupted process can still leave resources behind, so the required
`e2e-` name prefix is also the cleanup marker.

`NICO_UI_E2E_UNASSIGNED_MACHINE_ID` must identify a Machine returned to the
provider session at `NICO_UI_E2E_SITE_ID`, in `Ready` or `Reset`, with no
existing Instance Type association, and capable of satisfying the disposable
Instance Type used by the workflow.

The allocation update and two-instance batch require at least two disposable,
currently allocatable units on `NICO_UI_E2E_INSTANCE_TYPE_ID`. The harness
requires `NICO_UI_E2E_DISPOSABLE_CAPACITY_UNITS` to be an integer of at least
`2` as an explicit operator acknowledgement; NICo remains the authority and
the run fails if that capacity is not actually available. The single-instance
workflow is terminated before batch launch, so the suite never intentionally
consumes more than two test units at once.

The live provider workflow creates, updates, and removes an invitation, but it
does not accept it. Acceptance requires a separate authenticated session for
the invited tenant organization and is covered by the deterministic suite.
No live invitation-acceptance step runs unless a future deployment profile
explicitly adds that separate tenant context and workflow.

Provider mutation inputs:

```bash
export NICO_UI_E2E_BASE_URL=http://127.0.0.1:8888/nico-ui/
export NICO_UI_E2E_ALLOW_MUTATIONS=1
export NICO_UI_E2E_NAME_PREFIX=e2e-nico-ui
export NICO_UI_E2E_SITE_ID=DISPOSABLE_SITE_ID
export NICO_UI_E2E_TENANT_ID=DISPOSABLE_TENANT_ID
export NICO_UI_E2E_INSTANCE_TYPE_ID=EXISTING_INSTANCE_TYPE_ID
export NICO_UI_E2E_UNASSIGNED_MACHINE_ID=DISPOSABLE_UNASSIGNED_MACHINE_ID
export NICO_UI_E2E_INVITABLE_TENANT_ORG=DISPOSABLE_INVITABLE_ORG
export NICO_UI_E2E_DISPOSABLE_CAPACITY_UNITS=2
export NICO_UI_E2E_PROVIDER_TOKEN=SHORT_LIVED_PROVIDER_ADMIN_JWT
npm run test:e2e:live
```

Tenant instance mutation inputs add the networking and operating-system IDs:

```bash
export NICO_UI_E2E_BASE_URL=http://127.0.0.1:8888/nico-ui/
export NICO_UI_E2E_ALLOW_MUTATIONS=1
export NICO_UI_E2E_NAME_PREFIX=e2e-nico-ui
export NICO_UI_E2E_SITE_ID=DISPOSABLE_SITE_ID
export NICO_UI_E2E_TENANT_ID=DISPOSABLE_TENANT_ID
export NICO_UI_E2E_INSTANCE_TYPE_ID=EXISTING_INSTANCE_TYPE_ID
export NICO_UI_E2E_VPC_ID=DISPOSABLE_VPC_ID
export NICO_UI_E2E_OPERATING_SYSTEM_ID=TEST_OPERATING_SYSTEM_ID
export NICO_UI_E2E_SUBNET_ID=DISPOSABLE_SUBNET_ID
export NICO_UI_E2E_DISPOSABLE_CAPACITY_UNITS=2
export NICO_UI_E2E_TENANT_TOKEN=SHORT_LIVED_TENANT_ADMIN_JWT
npm run test:e2e:live
```

The network mutation case requires an exact `Registered`, online,
tenant-associated site with native networking enabled; a `Registered` tenant
Allocation at that site; and a `Ready` tenant IPv4 IP Block reserved there.
The IPv4 block must support both the classic Subnet leg and the subsequent FNN
VPC Prefix leg. The test creates its own VPC, Subnet, and FNN VPC Prefix,
verifies the persisted configuration through canonical detail GETs, waits for
`Ready`/`Error`, and waits through deletion until each detail endpoint returns
`404`. The base URL may target any live DANTE UI backed by NICo; calling this a
MicroK8s test is valid only when that deployment has separately been verified
as MicroK8s:

```bash
NICO_UI_E2E_BASE_URL=http://127.0.0.1:8888/nico-ui/ \
NICO_UI_E2E_ALLOW_MUTATIONS=1 \
NICO_UI_E2E_NAME_PREFIX=e2e-nico-ui-network \
NICO_UI_E2E_SITE_ID=DISPOSABLE_SITE_ID \
NICO_UI_E2E_TENANT_ID=DISPOSABLE_TENANT_ID \
NICO_UI_E2E_IP_BLOCK_ID=READY_TENANT_IP_BLOCK_ID \
npx playwright test tests/e2e/live-network-mutations.spec.js --project=chromium
```

For the local MicroK8s topology, opt into an independent downstream check of
the NICo Core PostgreSQL model as well as the REST/UI assertions:

```bash
NICO_UI_E2E_MICROK8S_CORE_DB=1 \
NICO_UI_E2E_BASE_URL=http://127.0.0.1:8888/nico-ui/ \
NICO_UI_E2E_ALLOW_MUTATIONS=1 \
NICO_UI_E2E_NAME_PREFIX=e2e-nico-ui-network \
NICO_UI_E2E_SITE_ID=DISPOSABLE_SITE_ID \
NICO_UI_E2E_TENANT_ID=DISPOSABLE_TENANT_ID \
NICO_UI_E2E_IP_BLOCK_ID=READY_TENANT_IP_BLOCK_ID \
npx playwright test tests/e2e/live-network-mutations.spec.js --project=chromium
```

That option executes read-only queries through `microk8s kubectl` against the
`nico_system_nico` database in `postgres/nico-pg-cluster-0`. It correlates REST
IDs and requested fields with the downstream Core VPC, network-segment, and
VPC-prefix controller records, including controller `ready` and deletion state,
and attaches the observations to the Playwright result. Subnet and VPC Prefix
display-name changes are asserted through REST; the Core comparison covers
their controller-relevant identity, VPC, allocated prefix, and state because
the deployed PATCH path does not propagate that REST metadata to Core. The pod,
namespace, container, database, and MicroK8s command can be overridden with the
`NICO_UI_E2E_CORE_DB_*` and `NICO_UI_E2E_MICROK8S_COMMAND` variables.

Core persistence is not evidence of physical switch or DPU programming. The
sample MicroK8s deployment must expose and configure a separate network target
before hardware-side acceptance can be claimed.

The production artifact has no runtime package dependencies. The development
toolchain uses Playwright for browser tests. The build copies reviewed static
sources into `dist/`. DANTE runs `node scripts/build.js --embed` before
compiling so the report Visualizer can serve the same artifact directly from
its Go binary.

For local fixture development, serve `dist/` from an HTTP server after building. In a DANTE workflow, enable `global.visualizer.nico_ui`; the Visualizer injects live runtime configuration, serves the UI at `/nico-ui/`, and publishes `NICo UI` in the **Links** section. No UI assets or web container are copied to Spark. The existing NICo REST lifecycle owns the API and read-only Kubernetes backend tunnels.

### Portable Bash/Python demo bundle

Build a standalone zip from the current web client, runtime and DSX Codex plugin
(from the repository root):

```bash
./src/dsx/make-dsx-demo-installer
```

This rebuilds `dist/` each time and writes `src/dsx/artifacts/dsx-demo-installer.zip` plus
a SHA-256 checksum. Extract it on the demo computer, edit the included
`demo.env` (all endpoint, identity, terminal and installer settings), then run
`bash run.sh` inside the extracted `dsx-demo` directory. Both launchers read the
same file automatically; pass `/absolute/path/to/demo.env` to use an external copy. Open the printed localhost URL. The demo computer needs only
Bash and Python 3.10+: no DANTE, Go, Node, Docker or repository checkout.

The Python server supplies the static site, a same-origin NICo
REST proxy, and server-side token acquisition/renewal. Credentials are excluded
from the zip and browser config. Per-site Copy SSH profiles remain dynamic.
The portable server also supports browser terminals using a local VM helper or
system SSH to a remote VM host, with no DANTE dependency. See the
[terminal configuration](portable/CONFIGURATION.md#browser-terminal-remote-or-local-vm-host)
for both modes and environment variables.
**Open all terminals** in the tenant Instances view opens a responsive grid for
eligible instances at the selected site, with independent input, reconnect and
close controls. `NICO_TERMINAL_MAX_SESSIONS` in `demo.env` controls the server's
session limit (default 16, maximum 64).
Kubernetes workload status is available through the portable server's read-only
proxy. Configure `NICO_K8S_*` in `demo.env` for local kubectl or SSH to the cluster
host, including a VM helper command if the cluster runs inside a VM. No DANTE is
required; see [Kubernetes configuration](portable/CONFIGURATION.md#kubernetes-workload-status).
Run `bash install-codex-plugin.sh` to
install the bundled plugin using an existing Codex CLI. Its persistent source
lives under `CODEX_HOME`; Codex handles marketplace registration and the cache.
Start a new Codex task after installing or updating. The bundle's short
[README](portable/README.md) covers both commands; all variables, SSH tunnel
examples and upgrade instructions are in [CONFIGURATION.md](portable/CONFIGURATION.md).
`npm run package:portable` remains an alias for the builder. Run
`npm run test:portable` for the server, installer and packaging regression tests.

### Standalone Docker service

Build using this directory as the entire Docker build context; neither DANTE
nor Go is needed. The image runs nginx on port 8080 and serves the UI at `/`.
The existing DANTE build, embedding, and workflow configuration are unchanged.

```bash
cd src/dsx/nico-ui
docker build -t nico-ui:local .
cp docker/config.js /tmp/nico-ui-config.js
# Edit /tmp/nico-ui-config.js to set your NICo organization.
docker run --rm --name nico-ui --network dsx \
  -p 127.0.0.1:8080:8080 \
  -e NICO_REST_URL=http://nico-rest:8080/ \
  --mount type=bind,src=/tmp/nico-ui-config.js,dst=/usr/share/nginx/html/config.js,readonly \
  nico-ui:local
```

Use the existing Docker network shared by your DSX services in place of `dsx`,
and replace `http://nico-rest:8080/` with the NICo REST address reachable from
the container. Open `http://127.0.0.1:8080/`. The proxy removes
`/proxy/nico-rest/` and forwards the remaining path, query, request body, and
browser Authorization header to NICo. Browser requests stay on the UI origin.
HTTPS upstreams use certificate verification; private CAs require a mounted CA
bundle and corresponding nginx configuration.

| Deployment setting | Default | Description |
| --- | --- | --- |
| `NICO_REST_URL` | Required | Container-reachable NICo REST base URL, including scheme, optional base path, and trailing `/`. Set at container startup; nginx fails to start if omitted. |
| Published port | Container `8080` | Map to the desired host port, or expose through a Kubernetes Service/Ingress. |
| `/usr/share/nginx/html/config.js` | `docker/config.js` | Mount public runtime configuration (for example, a Kubernetes ConfigMap) to change organization or browser settings without rebuilding. |
| `/etc/nginx/templates/default.conf.template` | `docker/default.conf.template` | Mount a replacement to customize routing, upstream TLS trust, or additional backends. |

The bundled runtime config uses live data, organization `test-org`, and the
same browser JWT authentication described below. DANTE's development
service-account token acquisition is not part of this image. Kubernetes status
is disabled because its restricted proxy is provided by DANTE; enable
`kubernetesStatusEnabled` and set `kubernetesApiBasePath` only when deploying
an equivalent authenticated, read-only status backend. Runtime config is
public JavaScript and must not contain service credentials.

By default, live authentication uses a short-lived JWT from browser session storage:

```javascript
sessionStorage.setItem("nico.jwt", "YOUR_JWT")
location.reload()
```

Generated DANTE NICo development workspaces instead enable
`global.visualizer.nico_ui.development_auth`. In that mode the Visualizer
obtains and refreshes a short-lived service-account token server-side and
overrides the `Authorization` header on NICo REST proxy requests. Neither the
development client secret nor its JWT is sent to browser JavaScript. DANTE
configures the service account's organization-scoped roles through Keycloak's
supported administration interface. The DANTE development-auth contract always
grants that identity both `NICO_PROVIDER_ADMIN` and `NICO_TENANT_ADMIN` for the
configured organization. When `developmentAuthEnabled` is present in DANTE's
generated configuration, the UI exposes each perspective only after its
admin-only canonical `current` endpoint succeeds; a missing or rejected role
context stays hidden. For
browser-token authentication, the UI derives roles from the signed JWT claims;
an identity with no recognized claim remains read-only. Role presentation never
replaces NICo authorization: every resource and mutation still passes through
the official REST API, and a `403` removes the rejected action for the session.

The page loads the same Kaizen UI Foundations 1.7.0 stylesheets used by DANTE's report visualizer and includes local fallback styles. Deterministic, OpenAPI-aligned demo records live in `mock-data.js`; `app.js` adapts those records into the UI.

## Software stack introduction

Open **Explore → Software stack** (or `/nico-ui/#software-stack`) for an interactive introduction to the demo architecture. The diagram renders as SVG so text and edges stay sharp as it scales. Drag the stack or focus it and use arrow keys to rotate. Scroll over the diagram to zoom toward the pointer (60%–300%), or use **+** / **−** while focused. Browser Ctrl/Cmd-scroll zoom is preserved. Hover or focus a layer card to isolate it; select a card to pin that layer. **Reset view** restores the full stack, rotation, and zoom. The view follows the application theme and works with touch and keyboard input.

The five rotatable 3D planes show Dynamo and NVCF on a blue Platform & Applications layer; NVKE and guest VMs; Launch Layer and VMaaS cloud services; NICo and RMS infrastructure control; and simulation infrastructure provided by StratumSim and executable vmctl host VMs. The NVKE plane spans the full cloud-services footprint and carries a centered 3×3 grid of illustrative guest VM cubes. NVKE provides an API which provisions Kubernetes clusters and calls down into LaunchLayer to provision nodes. Launch Layer is a front-end infrastructure API layer for BMaaS and VMaaS. It provides tenant compute and VPC provisioning and management APIs, and abstracts infrastructure scale out complexity from tenants. The cards describe these responsibilities without an embedded deployment diagram. The Kubernetes icon sits on the NVKE platform and is bundled locally from the official logo linked by the [Kubernetes icon guide](https://github.com/kubernetes/community/blob/main/icons/README.md); its source and license are recorded in `vendor/SOURCES.txt`. Device-interface emulation is part of StratumSim, not a separate plane. vmctl host stand-ins are distinct from tenant VMs provided by VMaaS. The illustration explains logical responsibilities, independent of live inventory or whether all depicted services are enabled.

## Bulk prerequisite setup

In **Guided onboarding**, **Create prerequisites** prepares one complete instance
launch path at the selected site for the current tenant. It reuses compatible
resources and creates missing provider IP space, the tenant invitation (and
acceptance), Instance Type, machine association, compute allocation, network
allocation and derived tenant IP Block, VPC, address space, and Operating System.
It waits for each dependency to become ready. **Launch prepared instance** then
opens the normal, editable launch form with the resulting resources selected.
Bulk setup never launches an instance itself.

A Registered, online site must already exist. Tenant, network and Operating
System resources are prepared before checking free hardware. Instance Types can
be reused or described from observed capabilities even when their machines are
busy. With no free, tenant-usable Ready/Reset machine, setup saves its progress
and shows **Check capacity**; machine association, compute reservation and launch
readiness wait for available hardware. Resuming reuses the prepared resources.
With no known type or hardware capabilities, the independent resources are still
prepared and the UI explains that an Instance Type needs attention.
Site registration, Expected Machine ingestion, credentials, and measured
boot remain deployment prerequisites. Bulk setup requires both Provider admin
and Tenant admin permissions under the current API organization; changing the
operator view does not grant permissions. Incomplete required inventory blocks
setup before any creation.

New resources use the existing booth defaults: one compute unit, an IPv4 `/24`
tenant allocation (or the parent size for narrower blocks), a `/28` address space
(or the tenant block size when narrower),
and an iPXE definition that exits to the host's installed OS with phone home off.
Existing complete network chains and usable OS definitions are preferred.
Existing IPv4 allocations down to `/31` for FNN or `/30` for Ethernet can be reused;
the demo prefix size is a default, not a minimum required allocation. FNN sites use VPC Prefixes;
Ethernet virtualizer sites use Subnets. Optional InfiniBand and NVLink resources
are not part of this action. Use the individual forms below to customize these
settings before running bulk setup.

The browser stores resource IDs, names, and progress in local storage, scoped by
API endpoint, organization, provider, tenant, and site. It does not store boot
scripts or credentials. An error preserves accepted resources; **Retry setup**
rechecks their identity and readiness. An uncertain create request is reconciled
without repeating it. A definitive HTTP conflict is recorded as rejected, so a
retry can reuse compatible resources instead of waiting for a creation that never
happened. If an old request has no confirmed result but a complete ready network
already exists, setup can reuse that network without resubmitting the old request.
Its unknown outcome remains in the journal and is shown separately in the UI.
An existing Pending allocation is still tracked instead of bypassed. The UI
preserves the server explanation in its progress error.
Reopening the page does not resume writes automatically. Interrupted progress is
shown as **Paused**, with a **Resume setup** button, rather than displaying an
old Waiting label as if a request were still running.
Keep this browser storage to retain that recovery record. Browsers with Web Locks
also prevent concurrent bulk setup for the same scope in multiple tabs.

## Booth onboarding defaults

Opening a create form from **Guided onboarding** prefills editable demo values.
Click the step, review the form, and submit; no typing is needed for the default
path. Switch between Provider and Tenant views at the handoff and wait for
controller readiness before continuing. The guide stays visible as resources
converge, then opens the final Instance for inspection. The walkthrough has 13
required steps; InfiniBand and NVLink partition creation are available on the
Network page.

**Instances → Launch instance** opens immediately with a loading indicator while
it refreshes inventory, then displays the same editable defaults. Cancel or Escape
closes the dialog even while loading. It supplies the next unused worker name, current
tenant and site, capacity, operating system, and network interface. When the
allocated instance types have no available capacity, it selects a Ready,
healthy, unallocated machine if targeted placement is enabled. Missing resources
still need to be supplied; opening the form does not create an instance.

| Resource | Default |
| --- | --- |
| Provider IP Block | Next unused `10.x.0.0/16` beginning at `10.60.0.0/16`, IPv4, DatacenterOnly; skips overlapping returned blocks |
| Expected Machine | Next unused NICo local VM lab MAC/serial/DPU identity, with the lab's factory BMC credentials |
| Tenant invitation | Current tenant organization, falling back to the configured organization |
| Instance Type | Capabilities from a Ready/Reset unassigned Machine at the selected Site |
| Machine association | One eligible Machine at the Instance Type's Site |
| Compute Allocation | Ready Instance Type, one machine |
| Network Allocation | Ready provider root block, a child `/24` (or a smaller child for a narrower parent) |
| VPC | Site-default virtualization and a Ready NVLink default partition when supported |
| Address space | Ready VPC, tenant IP Block, child `/28` (adjusted for narrower parents) |
| Operating System | `#!ipxe` followed by `exit`, returning to the host's installed OS; phone home disabled |
| Instance | Allocated Instance Type with capacity or an eligible healthy targeted Machine, Ready VPC and OS, Subnet or FNN prefix interface (auto network for FLAT), and InfiniBand when advertised by the selected compute |

Names use `dsx-demo-<resource>-<number>` and skip existing names. Dependency
selection prefers resources just created in the walkthrough, constrained by the
existing Site, tenant, readiness, and authorization filters. Ordinary resource
page forms retain their existing defaults. Optional settings remain optional;
editing a value overrides the suggestion.

The host defaults match `src/dante/pkg/dsx/nico_vm/assets/nico-local/provision.sh`;
they do not deploy new host VMs. Matching hosts, Site registration, measured-boot
approval, and controller discovery remain deployment prerequisites. Change the
BMC identity and credentials for other hardware. The boot-from-disk default
matches the local VM lab's connectivity workflow; it does not install an OS or
produce a phone-home event. Supply an installation script for that use case.
The UI continues to use its configured live NICo API and never bypasses API
validation or simulates readiness. Default credentials are submitted through
the existing write-only path and are cleared before request validation.

## Included workflows

- Guided provider-to-tenant onboarding in infra-controller dependency order,
  including deployment-registered Site selection, provider root IP Block and
  Expected Machine creation, discovered Machine readiness, and explicit
  out-of-band measured-boot guidance.
- Kubernetes component management across NICo Core, REST/workflow, Temporal, data/security, MetalLB, and DOCA Platform/DPF.
- Machine, rack, DPU, health, firmware, and attestation inspection.
- Tenant Account invitation, capability replacement, acceptance, and deletion.
- Allocation and allocation-constraint create, update, and deletion, with
  repeatable site-scoped Instance Type and root IP Block selectors for every
  constraint resource.
- Instance Type create, update, deletion, and Machine association management,
  including multi-select association from eligible Machines returned by NICo.
- VPC create, update, deletion, and eligible non-FNN-to-FNN
  conversion; classic Subnet or FNN VPC Prefix CRUD selected from the VPC's
  virtualization type.
- InfiniBand and NVLink logical-partition CRUD, including VPC and Instance
  association visibility and observed NVLink-domain identifiers returned by
  NICo.
- Single and batch Instance launch, full update projections, reboot/status
  history, related Machine/Allocation navigation, and termination.
- Raw-iPXE Operating System registration, SSH keys, and an explicit unsupported
  state for credential inventory. Overview summarizes task runs, machine health
  findings, and recent audit activity; Infrastructure provides task and firmware run
  management.

## Included interaction

- Navigate between workflow-oriented sections.
- Select a site and reconcile its health, capacity, allocation, and activity.
- Filter machines by text or lifecycle status, choose visible columns, and
  paginate the complete result set.
- Open stable `#machines/<machine-id>` links directly; the selected site follows
  the linked machine's scope.
- Filter Kubernetes components by name, state, or namespace and inspect readiness, restarts, versions, and recent observations.
- Select resources to open operational detail drawers.
- Run API-authorized CRUD workflows with site-capability and tenant-scope gates;
  accepted asynchronous changes are refreshed and polled from canonical NICo
  detail endpoints before the UI reports convergence.
- Toggle light and dark themes.

## Data model

The mock records follow the major NICo OpenAPI objects and identifiers,
including `Site`, `Machine`, `InstanceType`, `IpBlock`, `TenantAccount`, `Allocation`,
`ExpectedMachine`, `OperatingSystem`, `VPC`, `Subnet`, `Instance`, and `TaskRun`.
Explicit local mock mode remains a
read-only presentation fixture. The broader Browser CRUD fixture additionally
models `VpcPrefix`, `InfiniBandPartition`, and `NVLinkLogicalPartition` with the
live client and an authorization-aware REST boundary, so mutations, refreshes,
status transitions, associations, and deletion propagation are observable end
to end.

## Hardware inventory and lifecycle

Infrastructure is the single inventory workspace. Its Machines view combines
expected and discovered machines in the existing searchable table. Discovery is
reconciled using an explicit machine ID, or a unique serial within the same site
while the API link catches up. Ambiguous records remain separate. Expected-only
rows are labeled Expected, with discovery unverified if machine inventory failed.
Initializing machines contribute to the lifecycle count.

Every machine, rack, and tray row has a **View summary** button. It opens grouped
label/value cards for identity, placement, firmware, power, and observed state.
Rack summaries include each returned component's firmware version and a link to
its tray summary; a rack-wide version is never inferred from component versions.
Missing firmware is shown as Not reported. Expected hardware shows registration
data, with no implied discovery or telemetry. Machine summaries include returned
hardware capabilities and retain the existing tenant visibility restrictions.
Rack and tray details keep the expandable, credential-redacted JSON response.

The same workspace contains Racks & equipment, Operations, and Registrations.
These retain expected racks, machines, switches and power shelves; observed rack
and tray inventory and validation; power, firmware and bring-up operations; and
tasks, firmware runs and operation rules. There is no separate Hardware sidebar
item. Existing `hardware` URLs continue to open these Infrastructure sections.

Provider administrators at Flow-enabled, provider-owned sites also see a rack
hardware summary and uniquely matched tray power/firmware in the machine table.
Missing telemetry is labeled Not reported; failed collections remain unavailable
or partial. A tenant view never supplements machines with provider tray data.
NICo's selected RMS backend is not inferred from these fields.
See [Hardware inventory and lifecycle](HARDWARE.md) for API paths, all editable
parameters, authorization rules, examples, batch semantics and verification.

## Automatic refresh

Live pages refresh NICo inventory and Kubernetes workloads every 15 seconds
after the previous refresh completes. Hardware inventory and open resource
details (including status history and associations) refresh with the page.
External creates, updates, and deletes appear without reloading the browser.
Filters, input focus, and unfinished workflow forms are preserved; polling
waits while a mutation is being submitted and retries after read failures.
Mock mode remains a static fixture.

| Runtime configuration | Default | Description |
| --- | --- | --- |
| `refreshIntervalMs` | `15000` | Positive interval in milliseconds between completed live refreshes. Invalid values use the default. |

For standalone deployments, set `refreshIntervalMs: 30000` in
`window.NICO_UI_CONFIG` to refresh every 30 seconds. DANTE's embedded UI uses
the 15-second default.

## Resource links

Opening a resource updates the browser URL. Copy the address or use **Link to
this resource** in a detail drawer to share it. Reload and browser Back/Forward
restore the resource, operator perspective, and site. Infrastructure equipment tabs and details
also have URLs. Links use the fragment, so they work under DANTE's `/nico-ui/`
path or a custom proxy path without additional server routes.

Examples (replace identifiers with records from your deployment):

```text
/nico-ui/#provider/tenants/allocation/allocation-id?site=site-id
/nico-ui/#tenant/instances/instance/instance-id?site=site-id
/nico-ui/#tenant/network/vpc/vpc-id?site=site-id
/nico-ui/#provider/hardware/expectedMachines/expected-machine-id?site=site-id
/nico-ui/#provider/hardware/racks/A%2F12?site=site-id
/nico-ui/#tenant/network?site=site-id
```

| URL part | Description |
| --- | --- |
| Perspective | `provider`, `tenant`, or `read-only`; selects an available operator view. A link never grants additional access. |
| Page | A navigation page such as `tenants`, `instances`, `network`, or `hardware`. |
| Resource kind | Drawer kind from the table below, or a Hardware collection. Omit the kind and ID for a page link. |
| Resource ID | URI-encoded identifier; encode `/` as `%2F`, for example. Omit the ID to link to a Hardware tab. |
| `site` | Optional site ID; `all` selects all returned site scopes. Resource links include their site where known. |

| Page | Resource kinds |
| --- | --- |
| `sites` | `site` |
| `machines` | `machine` |
| `tenants` | `tenant` (Tenant Account ID), `allocation`, `instanceType` |
| `instances` | `instance` |
| `network` | `vpc`, `subnet`, `vpcPrefix`, `infinibandPartition`, `nvLinkLogicalPartition` |
| `platform` | `component` |
| `configuration` | `os`, `ssh`, `credential` (when returned) |
| `hardware` | `expectedRacks`, `expectedMachines`, `expectedSwitches`, `expectedPowerShelves`, `racks`, `trays`, `tasks`, `taskRules`, `taskRuns` |

Links use the current deployment's configured organization and API identity.
A dual-role identity follows the perspective in the link. Unavailable scopes,
malformed links, and missing resources display an explicit message. A missing
resource link is retained, and background refresh can open the detail when the
resource becomes available. Existing `#page`, `#machines/<id>`, and collection
links such as `#instances/<id>` remain supported in the current perspective.
The former Racks & DPUs and Hardware pages are part of Infrastructure. Existing `#racks`,
`#racks/<id>`, and `#racks/rack/<id>` links, including perspective-prefixed
`#provider/racks` and `#provider/racks/rack/<id>` forms, open the Infrastructure racks
tab or rack detail while preserving the requested perspective and site.
Shared rack links use `#<perspective>/hardware/racks/<id>?site=<site-id>`.
### Onboarding terminal commands

Each required and optional onboarding step includes **CLI command**. The dialog
uses the current Site, tenant, and authorized inventory to prefill editable
inputs, then offers a command, shell script, and JSON input download. It never
executes a command on DANTE or submits a mutation. Existing resources default to
verification; select **Create new resource** to prepare a separate creation.
Site registration, automatic provider IP Blocks, and discovery use read-only
commands because their lifecycle is controlled by NICo. CLI commands use
`nicocli --config "$HOME/.nico/config.dante.yaml"`.

**CLI download & setup** provides macOS ARM64/x86-64 and Linux ARM64/x86-64
binaries when the Visualizer's `nico_ui.cli_download_directory` is configured.
Place builds named `nicocli-darwin-arm64`, `nicocli-darwin-amd64`,
`nicocli-linux-arm64`, and `nicocli-linux-amd64` in that directory. Only those
filenames are downloadable. The setup command verifies SHA-256, installs into
`~/.local/bin`, and creates a mode-600 config without replacing an existing
config. Keep `~/.local/bin` on PATH for later terminal sessions.

Development-auth configs contain the public `dante-development-proxy` marker;
DANTE replaces it with its server-held identity at the existing trusted proxy.
Other deployments require the user's approved CLI authentication configuration.
No secret, token command, or server-side command execution is added by this UI.
`prepared_os_file` optionally supplies a private Operating System JSON draft,
including iPXE and cloud-init. Like `prepared_machine_file`, it is served only
in live development-auth mode and loaded only while preparing that step. Draft
contents are not persisted in browser storage. A draft for an already-declared
machine cannot produce another create command without changing its identity.

Command compatibility can be checked against the REST CLI from
`infra-controller/rest-api/cli`. Browser tests cover all step buttons, editable
inputs, multiple instance types, prepared OS data, setup downloads, narrow
screens, and the absence of API writes when preparing commands.

The final **SSH into an Instance** step selects a Ready Instance and one of its
returned IP addresses. It shows a generic `ssh user@address` example with an
editable guest username. It does not execute SSH, retrieve private keys, or
include any simulator helper, jump host or tunnel. The user's own terminal must
have the appropriate SSH identity and network access.

The launch form offers named synced SSH key groups associated with the selected
site. Select an existing group instead of pasting group UUIDs. DANTE or another
operator can register public keys and groups through the standard NICo APIs.

Browser terminals belong to DANTE's **Instance SSH** page at `/instance-ssh/`.
NICo UI has no browser-terminal assets or terminal action. See
[`INSTANCE_SSH.md`](../../report-visualizer/INSTANCE_SSH.md) for the DANTE setup.
