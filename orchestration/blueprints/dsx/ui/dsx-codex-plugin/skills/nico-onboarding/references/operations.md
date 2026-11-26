<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Onboarding operation reference

This is the executable contract distilled from the source UI, not permission to
call every endpoint. Follow the [numbered step guide](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico-onboarding/references/steps.md) in order and show
its official documentation at each step. Respect an explicitly narrower scope.
Check deployment-matched OpenAPI before sending a body; the UI revision
is recorded in [source notes](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico-onboarding/references/source-and-parity.md). Braced values below are resolved
IDs, not names, and are URL-encoded when forming paths.

REST paths below are relative to `/v2/org/{org}/nico`. Use provider context for
foundation/capacity and tenant context for acceptance/workload. Success always
requires canonical read-back and the correct ownership and selected dependency chain.

## Phase 1: provider foundation

### 1. Use the registered Site

List `GET /site`, select by ID, then `GET /site/{siteId}`. Require the intended
Registered site. Capture `isOnline` and capabilities, distinguishing false from
unknown. An explicitly offline site blocks reconciliation-dependent creation;
unknown connection state must be investigated rather than called online. Site
Agent deployment/registration is external to this flow. No site-create call.

For a tenant-only run, verify existing prerequisites without registering hardware
or altering provider overlays. If prerequisite inventory is not authorized, request
provider assistance instead of interpreting invisibility as absence.

### 2. Establish provider root IP Blocks

Reuse a Ready root block at the selected site that matches the desired overlay.
The source UI allows `POST /ipblock` with:

- `name`, `siteId`, `routingType` (`DatacenterOnly` or `Public`), `prefix`
  (network address, without slash), integer `prefixLength`, `protocolVersion`
  (`IPv4`/`IPv6`); optional `description`.
- Validate network alignment and protocol using an IP parser; source UI ranges are
  IPv4 1–32 and IPv6 1–128. Do not invent the site's overlay CIDRs.
- Verify `GET /ipblock/{id}` reaches Ready and matches the chosen site/CIDR/routing
  and provider/root ownership. Repeat only for requested configured overlays.

**Version distinction:** newer upstream bootstrap documentation describes Site
IP Blocks auto-created from reported fabric prefixes. Inspect the deployment's
schema/inventory first. On that path, wait for automatic inventory and select it;
do not POST duplicate provider blocks. See the shared
[provisioning reference](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico/references/provisioning.md#version-sensitive-site-ip-blocks)
for checking active fabric-prefix compatibility before recommending an existing
auto-inventoried block. Ready and an automatic-looking name alone are insufficient.

### 3–4. Expected Machine → discovered Machine

List `GET /expected-machine?siteId=...`, matching exact site, BMC MAC and chassis
serial. Resolve duplicates/conflicts rather than creating another record. For new
hardware, `POST /expected-machine` requires `siteId`, `bmcMacAddress`,
`chassisSerialNumber`. Optional inputs include `name`, `bmcIpAddress`,
`defaultBmcUsername`, `defaultBmcPassword`, `rackId`, `skuId`, `manufacturer`,
`model`, `fallbackDPUSerialNumbers` (string array), `labels` (string map), and
`isDpfEnabled`. Only send `hostLifecycleProfile: {"disableLockdown": true}` for an
explicitly chosen exception; never enable it to unstick onboarding.

Use deployment limits; source UI bounds chassis serial to 32, username to 16,
password to 20 characters. Don't truncate inputs to satisfy them. Optional credential
fields may still be needed for first contact unless configured sources supply them.
Never retry registration because credentials are missing from a response.

Read `GET /expected-machine/{id}` until it has `machineId`. Then read
`GET /machine/{machineId}` and verify that exact ID at the selected site. New
capacity must reach Ready or Reset before association/placement. For a discovery
milestone being reused or resumed, InUse also establishes that the exact machine
was discovered; it does not establish fresh capacity. Use
`readyStates: ["Ready", "Reset", "InUse"]` for the durable Step 4 Machine record,
retain the exact Expected Machine link, and verify any selected type association
at Step 7. Confirm these identities in refreshed inventory. The Expected Machine
record alone does not complete discovery. No direct Machine-create call.
BMC reachability, site credentials and measured-boot approval may require operator
work. Preserve the record and report the blocker; do not automatically power-cycle,
approve all machines, rotate credentials, or replace the whole expected-machine table.

## Phase 2: provider-to-tenant capacity

### 5. Establish and accept the Tenant Account

Use complete `GET /tenant/account` and exact provider/tenant organization identity
for reuse. For a new relationship, provider `POST /tenant/account` with
`{"tenantOrg":"chosen-org"}`. Source UI permits letters, digits, underscore and
hyphen; check deployed validation. Read `GET /tenant/account/{id}` until Invited
or already Ready. The invitation action uses `readyStates: ["Invited", "Ready"]`
so later acceptance does not make the saved invitation appear incomplete.

Acceptance is tenant `PATCH /tenant/account/{id}` with `{}` or
`{"tenantContactId":"chosen-user-id"}` when required. It does not send a synthetic
`status: Ready`. Require this identity to represent the invited organization and
read back Ready. The separate acceptance gate always uses `readyStates: ["Ready"]`;
compute/network allocations depend on this accepted account, not just the invitation
milestone. If only provider access is configured, retain the invitation ID
and ask for the tenant connection/operator acceptance. Do not create allocations
for an unaccepted invitation.

Account ID and tenant ID differ. Resolve the accepted account's `tenantId` for
allocation/instance bodies. A service account can expose both identities in one
organization; reuse an established relationship and actual permissions rather than
forcing an invitation to itself. Ordinary identity retrieval may initialize these
entities; use existing verified context and deployment-supported setup behavior.

Targeted instance creation is an optional capability, not a prerequisite for the
normal Instance Type path. Do not grant it automatically. If explicitly requested,
fetch complete capability detail before `PATCH /tenant/account/{id}` with the
replacement `siteCapabilities` array. Preserve unrelated defaults and overrides;
never replace unseen sites with an empty list. Verify the effective site permission.

### 6–7. Instance Type and associations

Select a Ready site-local Instance Type that fits the requested hardware. Creating
one uses provider `POST /instance/type` with `name`, `siteId`, `labels`, and
`machineCapabilities`; optional `description`, `controllerMachineType`.
Capabilities are chosen from actual hardware and user needs. Source create fields
are `type`, `name`, `frequency`, `capacity`, `vendor`, `count`, `inactiveDevices`,
`deviceType`; omit response IDs/status and don't fabricate a GPU model or count.
Verify the new type reaches Ready through `GET /instance/type/{id}`.

Associate selected same-site, known Ready/Reset machines that are unassigned and
eligible for that type using `POST /instance/type/{id}/machine` with
`{"machineIds":["resolved-machine-id"]}`. Reuse an existing correct association.
Use the workflow helper's single-machine plan/apply to capture the pre-write baseline.
Do not steal a machine from another type/tenant or replace associations implicitly.
Verify the exact links through `GET /instance/type/{id}/machine` and machine detail.
For the durable Step 7 record, use the exact `instanceTypeId` in `expected` with
`readyStates: []` and `requireFields: ["instanceTypeId"]`; see the
[association record](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico-onboarding/references/execution.md#durable-action-records). This records the stable
association, not placement eligibility. Recheck candidate Ready/Reset state,
health, ownership, and unassigned capacity before launch. After this run's Instance
starts, its Machine may be InUse with the same valid association; that is not a
reason to recreate an association or claim it failed on resume.
Partial inventory may provide individually verifiable choices, but cannot prove
fleet-wide absence or sufficient total capacity. NICo remains the capacity authority.

### 8–9. Compute and network allocations

Each guided creation is provider `POST /allocation` with `name`, `tenantId`,
`siteId`, optional `description`, and exactly one positive Reserved constraint.
Create/reuse separate compute and network allocations, not an unconstrained one.

Compute request shape:

```json
{
  "name": "chosen-compute-allocation",
  "tenantId": "resolved-tenant-id",
  "siteId": "resolved-site-id",
  "allocationConstraints": [{
    "resourceType": "InstanceType",
    "resourceTypeId": "resolved-instance-type-id",
    "constraintType": "Reserved",
    "constraintValue": 2
  }]
}
```

Network uses `resourceType: "IPBlock"`, the selected **provider root** block ID,
and the requested **child prefix length**, not number of addresses, as
`constraintValue`. For example, a /24 child of a /16 uses 24. Compute's value
is the positive integer machine count. Validate remaining capacity and prefix
bounds; let NICo assign the concrete child network.

Read `GET /allocation/{id}` until Registered and compare tenant/site and requested
constraints. For network, resolve the constraint's `derivedResourceId`, then verify
that IP Block is Ready, belongs to the chosen tenant/site, and has the intended
prefix. Use this derived tenant block for VPC address space. Do not mark the step
complete from Registered alone or use a provider block as tenant address space.

For an explicit **tenant capacity only** request, this is the stop point after
tenant/site visibility also succeeds. Report the account, type, associations and
both allocation IDs. The default full onboarding guide continues below; no new
outcome-selection question is needed. Continue collecting each step's settings
and execution authorization as required.

## Phase 3: tenant workload

### Optional fabric

Offer fabric only if needed and supported. Reuse Ready same-tenant/site partitions.
Before creating InfiniBand, require a Registered tenant allocation at the selected
Registered site. Before creating NVLink, require a tenant-associated Registered
site with advertised NVLink support. For either, the site must not be explicitly
offline; verify these prerequisites again on resume.
Create InfiniBand with tenant `POST /infiniband-partition` (`name`, `siteId`, optional
`description`, `labels`) before launch when physical IB interfaces are requested.
Create NVLink with `POST /nvlink-logical-partition` (`name`, `siteId`, optional
`description`) before creating a VPC that should use it as the default. Require
advertised NVLink support. Read the respective detail until Ready. Do not invent
keys, MTU, link rates, device identities, or a standalone NVLink-domain-create API.

### 10. VPC

Require a Registered allocation for this tenant/site and a Registered site that is
not explicitly offline. Reuse a compatible Ready VPC or tenant `POST /vpc` with
`name`, `siteId`, `labels`, optional `description` and `networkVirtualizationType`.
Omit the type only when the user chose the site default; inspect the actual returned
type before creating address space. FNN requires native networking support.

An advertised `nativeNetworking` capability is not proof that Core's FNN deployment
configuration is present. When that configuration is available through existing
read access, check it before proposing FNN. Resolve known missing deployment settings
before creating an FNN VPC; do not invent site-wide network parameters or silently
substitute another VPC type. If Core later
reports `FNN VPC found but no FNN config found`, preserve the accepted resources and
report the deployment prerequisite. A resulting simulated DPU heartbeat timeout
can be a consequence of failed network-config retrieval, so inspect the underlying
error before proposing a restart or reprovision.

Optional fields only when requested: `routingProfile`, `routingProfileOverrides`,
`vni`, `networkSecurityGroupId`, `nvLinkLogicalPartitionId`. Explicit routing profile
and overrides require FNN plus effective targeted-instance-creation capability.
The reviewed UI accepts `internal`, `external`, `privileged-internal`; verify the
deployed enum. It validates requested VNI 0–65535. Security groups must be Ready and
same tenant/site with site support. An NVLink default must be Ready and supported
at that site. Verify the exact VPC by `GET /vpc/{id}` until Ready.

### 11. Address space

Select a Ready tenant block at the VPC's site. Requested prefixes cannot be broader
than that block. Use the actual VPC type:

| Type | Create | Body |
| --- | --- | --- |
| FNN | `POST /vpc-prefix` | `name`, `vpcId`, `ipBlockId`, `prefixLength` |
| ETHERNET_VIRTUALIZER | `POST /subnet` | `name`, `vpcId`, `ipv4BlockId`, `prefixLength`; optional `description` |
| FLAT | None | Skip this stage; launch with `autoNetwork: true`, no `interfaces` |

Source UI accepts /8–/31 for VPC Prefix and /8–/30 for classic Subnet; classic Subnet
creation is IPv4-only there. Verify current endpoint/protocol constraints rather
than applying an IPv4 range blindly to IPv6. Omitted type in legacy UI uses classic
Subnet, but confirm legacy deployment behavior before relying on it. Read the
created address resource to Ready and verify exact VPC/block/assigned prefix.

### 12. Operating System

The guided create path is raw iPXE, scoped to tenant without a `siteId`:
`POST /operating-system` with `name`, `ipxeScript`, `phoneHomeEnabled`,
`allowOverride`; optional `description`, `userData`. Take boot content from the
user's chosen file/source; do not submit placeholder URLs or demo cloud-init.
Explain phone-home and override choices. Use supported metadata to verify
`GET /operating-system/{id}` reaches Ready; never log full boot/userdata content.

Reuse a compatible existing OS when selected. Image-based or templated OS setup
has additional requirements outside this raw-iPXE recipe: consult matching docs
and site capabilities before adapting the flow. Preserve a requested alternative
rather than silently converting it to raw iPXE.

### 13. Launch and verify the Instance

Tenant `POST /instance` needs `name`, `tenantId`, `vpcId` and exactly one of
`instanceTypeId` or `machineId`. The guided allocated-capacity path uses the selected
Instance Type. Direct `machineId` needs effective targeted permissions and a verified
eligible same-site machine; don't grant permission or allow unhealthy placement
implicitly. NICo derives instance site from the VPC/capacity; the UI's site selector
is not an extra create `siteId` field.

Use `operatingSystemId` for the selected OS, or the deployed schema's custom
`ipxeScript` path if explicitly chosen. For explicit networking:

- FNN: `interfaces: [{"vpcPrefixId":"resolved-prefix-id","isPhysical":true}]`.
- Classic: `interfaces: [{"subnetId":"resolved-subnet-id","isPhysical":true}]`.
- FLAT: `autoNetwork: true`, omit `interfaces` entirely.

Auto-network excludes both explicit interfaces and `secondaryVpcIds`. For explicit
Ethernet interfaces, do not mix Subnet-backed and VPC-backed interfaces (VPC Prefix
is VPC-backed), and allow at most one physical Ethernet interface. Secondary VPCs
require VPC-backed interfaces; their IDs must be unique and exclude the primary VPC.
Include optional description, labels, SSH key groups, userdata, secondary VPCs or
other fields only as requested and supported. Check OS `allowOverride` before
supplying instance userdata. Send `phoneHomeEnabled` consistently with the user's
selected boot-verification policy.

IB interface requests must refer to Ready same-site partitions and actual
supported physical devices/counts. NVLink subsets must obey device-index limits
and use the VPC default partition when set. Omitting the subset with a default
allows NICo's full default GPU association; explain that choice. Do not fabricate
fabric capabilities to make a sample payload valid.

Record the returned ID and read `GET /instance/{id}` to Ready, checking the selected
tenant, VPC, capacity and OS references. Retrieve all relevant pages of
`GET /instance/{id}/status-history`. With phone-home enabled, additionally look for
`BootCompleted`; it is a history event, not the top-level status to poll for.
If it is absent, poll history as a separate bounded verification stage, following
[the execution limits](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico-onboarding/references/execution.md). Stop on an error or the deadline. At the
deadline, report "Instance Ready; boot confirmation pending" and retain that next
check. Do not relaunch the instance to obtain the event.
