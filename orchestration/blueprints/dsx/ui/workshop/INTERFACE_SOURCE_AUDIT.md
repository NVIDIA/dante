# Cloned-source interface audit

Reviewed October 24, 2026 (America/Los_Angeles). This supplements [the public-documentation audit](PUBLIC_ACCURACY_AUDIT.md) with fresh Git clones and implementation checks.

## Result

The workshop remains aligned to its captured lab API, but it must not claim blanket compatibility with current main. All 118 course method/path pairs remain in the latest published NICo specification. The switch-create body needs a newer representation on current NICo. Current NICo and RMS also use different revisions of the RMS client contract.

The implementation review caught one additional course error: Flat networking does **not** universally require binding a HostInband segment to a VPC. Shared segments may be unbound; any existing binding must match the requested Flat VPC. Course descriptions, the plan export, simulated error text and generated AI skills now reflect that rule. NVL72 compute trays with managed DPUs are ineligible for the Flat alternative.

## Fresh checkouts

These are full, clean clones on `main`; existing DSX Services and DSX Simulation Lab checkouts were preserved.

| Repository | Exact commit | Local checkout |
| --- | --- | --- |
| infra-controller | `d84883cf94b632159ab74059ade50b23e4a1e1cf` | `/Users/ahunnargikar/go/src/github.com/dsx-ai-factory/infra-controller` |
| nv-rms | `98896358b96f6ebc7a684b9e549e2fad3a3830d6` | `/Users/ahunnargikar/go/src/github.com/dsx-ai-factory/nv-rms` |
| nv-rms-client | `85c77bc3159014d061b48cee77fdc0011970ef64` | `/Users/ahunnargikar/go/src/github.com/dsx-ai-factory/nv-rms-client` |

The workshop's older NICo commit `956544eb66ab86b60df9452d9ec649a711f82304` was fetched separately into the new NICo clone for comparison; the checkout remains on current main. No upstream source was edited.

## REST contract comparison

| Check | Result |
| --- | --- |
| Embedded contract versus exact Git source at course pin | All 118 operation definitions and 343 schemas match; SHA-256 `2096eb1db2c1767f6b6c9b7e463b7fea04dbcc6b36293527365694b27a8e74d0` |
| Course routes present in current published specification | 118/118 method/path pairs |
| Current versus pinned operation definitions | 46 differ; includes documentation/parameter/response changes and an operation-ID rename |
| Current versus pinned stored schemas | 82 differ; this includes schemas outside the guided examples |
| Guided request bodies against current schemas | 13/14 pass; Expected Switch create requires `nvosInterfaces` |
| CRUD body templates against current schemas | 42/43 pass; same Expected Switch exception |
| Bodies against the course's pinned contract | All 14 guided bodies and 43 CRUD templates pass |

Both specs advertise API `2.0.0`. The version string alone is insufficient to choose a request shape. Full differences, source hashes and RPC names are recorded in [assets/interface-source-audit.json](assets/interface-source-audit.json). The embedded contract was deliberately preserved; updating it requires choosing a matching lab release.

### Expected Switch on newer NICo

The current REST model requires a nonempty `nvosInterfaces` list. Each entry has `macAddress` and `isPrimary`; duplicate MACs and more than one explicit primary are rejected. A single port becomes primary automatically; for multiple unflagged ports REST defaults to the first. The legacy `nvosMacAddresses` input is ignored, rather than translated.

[Source: interface validation and create model](https://github.com/dsx-ai-factory/infra-controller/blob/d84883cf94b632159ab74059ade50b23e4a1e1cf/rest-api/api/pkg/api/model/expectedswitch.go#L30)

A current-main request shape is below. Every identity is synthetic; replace it with actual discovery/site values. No request was sent, and credentials/trust must already be configured or supplied through the deployment's supported mechanism.

```http
POST /v2/org/{org}/nico/expected-switch
Content-Type: application/json
```

```json
{
  "siteId": "26a97838-e1f4-58cc-93cc-c8d3398bd3aa",
  "bmcMacAddress": "02:8c:fe:31:a4:2e",
  "switchSerialNumber": "DEVLAB-03CD7E065E4344EC",
  "manufacturer": "NVIDIA",
  "rackId": "nvl72-r01",
  "nvosInterfaces": [
    {
      "macAddress": "02:8b:87:fb:44:7f",
      "isPrimary": true
    }
  ]
}
```

This NVL72 example illustrates the audited schema with the first tray’s authored interfaces and an example site UUID. It is an alternate release example, not a replacement for the workbench's pinned body. These NVOS interfaces are switch management Ethernet interfaces; they are not BlueField data ports or NVLink backplane links.

### Other source-confirmed REST rules

| Course area | Implementation check | Workshop implication |
| --- | --- | --- |
| Expected hosts | `APIExpectedMachineCreateRequest` accepts identity, credentials, interface intent and `isDpfEnabled`; ingestion still requires backend discovery/trust | Creating an Expected record does not finish ingestion or install DPF |
| Expected racks | Current REST ignores input `rackProfileId`; Core returns the authoritative profile/group and REST stores them | The older pinned requirement cannot be taught as a universal current requirement; use actual catalog/group association |
| Subnets | Current Ethernet Virtualizer Subnet create requires `ipv4BlockId`; explicitly rejects `ipv6BlockId`; IPv4 prefix length is 8–30 | FNN uses VPC Prefixes; retain the course's IPv4 subnet example for ETV |
| VPC Prefixes | Exactly one of `prefix` or `prefixLength`; further bounds depend on IP family/VPC | Existing course prefix-length example remains valid; do not submit both selectors |
| Flat instances | `autoNetwork: true`; no explicit interfaces/secondary VPCs/DPU extensions; no managed DPU | Flat remains a separate, capability-gated alternative |
| Capacity allocations | Instance Type constraint counts capacity; IP Block constraint is passed to child-prefix allocation | An IP constraint value is a prefix length, not a count of IP addresses |
| Templated iPXE OS | Exactly one site; image fields absent; template/artifact validation | An OS definition is not proof of a successful PXE boot |
| SSH key groups | Site associations synchronize; status reflects the association workflow | Wait for the relevant site's synchronization before provisioning; API acceptance does not prove SSH access |

Owning source files are indexed with exact commit URLs and digests in the JSON evidence.

## Flat networking: code versus guide

The public Flat guide says each HostInband segment must be bound to the Flat VPC. The allocation implementation explicitly permits shared **unbound** segments and rejects a conflicting existing binding. This behavior appears at the course pin as well as current main.

[Allocation implementation](https://github.com/dsx-ai-factory/infra-controller/blob/d84883cf94b632159ab74059ade50b23e4a1e1cf/crates/api-core/src/instance/mod.rs#L2505); [Update validation](https://github.com/dsx-ai-factory/infra-controller/blob/d84883cf94b632159ab74059ade50b23e4a1e1cf/crates/api-core/src/handlers/instance.rs#L1988); [Upstream allocation test source (inspected, not executed)](https://github.com/dsx-ai-factory/infra-controller/blob/d84883cf94b632159ab74059ade50b23e4a1e1cf/crates/api-core/src/tests/instance_allocate.rs#L802).

The corrected course no longer demands a binding in all cases. Operators still prepare HostInband connectivity, routing and isolation. Unbound sharing does not provide tenant traffic isolation by itself. This is a source-backed correction to the earlier documentation-only review.

## RMS: inspect the server's contract, not only the newest SDK

The authoritative protobuf files are in `nv-rms-client`, rather than the RMS server repository's local gNMI/switch proto directory.

- NICo pins `librms` **v0.11.0**, resolved in `Cargo.lock` to `85c77bc3159014d061b48cee77fdc0011970ef64`.
- RMS pins `librms` commit **`966d7a701d6b0f2b6a4c59a805b1b9c1cbeffb61`**.
- RMS's pinned v1 service has 50 RPCs and v2 has one. Their RPC names have corresponding server trait methods. This confirms wiring presence, not successful hardware behavior or complete feature implementation.
- Current client v1 has 52 RPCs and v2 has two. `CompareFirmwareObject`, `InspectScaleUpFabrics` and v2 `StartSystemValidation` are absent from the cloned server's pinned contract and implementation.
- New client fields include switch-image `allow_onie_recovery`, factory-reset `allow_ssh_fallback` and v2 fabric layout. Their presence in the newer client does not make them supported by the older server contract. NICo sets `allow_ssh_fallback: true` for a switch reset; this RMS build lacks that field and its requested fallback behavior must not be assumed.

[NICo dependency](https://github.com/dsx-ai-factory/infra-controller/blob/d84883cf94b632159ab74059ade50b23e4a1e1cf/Cargo.toml#L31); [Resolved client revision](https://github.com/dsx-ai-factory/infra-controller/blob/d84883cf94b632159ab74059ade50b23e4a1e1cf/Cargo.lock#L7204); [RMS dependency](https://github.com/dsx-ai-factory/nv-rms/blob/98896358b96f6ebc7a684b9e549e2fad3a3830d6/Cargo.toml#L34); [RMS-pinned v1 service](https://github.com/dsx-ai-factory/nv-rms-client/blob/966d7a701d6b0f2b6a4c59a805b1b9c1cbeffb61/proto/rack_manager.proto#L336).

The RPCs used for basic inventory/power remain available in both contracts. New RPCs/fields require release alignment and runtime capability verification; a successful basic call does not prove full NICo/RMS compatibility.

### Behavior confirmed in handlers

| Interface | Actual behavior | Course consequence |
| --- | --- | --- |
| `CreateNodes`, `ListNodeInventory`, `ListRacks` | RMS manages a Rack-to-Node registration hierarchy; registration may auto-create the rack | RMS registration is not a second tenant-facing ingestion API or inventory authority |
| `UpdateNode` | Method exists, but returns an in-band failure: `UpdateNode not yet implemented` | Do not promise generic RMS CRUD just because a protobuf method exists |
| `SetPowerState` | Registered target: `rack_id`, `node_id`, `operation`; synchronous `status`; rack power guard | Read operation status, then observed hardware state |
| `BatchSetPowerState` | Caller-supplied `NodeSet` with endpoints/credentials; ephemeral targets; synchronous per-node results and stats; empty `job_id` | No compulsory `CreateNodes` step for this path; do not poll an empty job ID |
| NICo RMS power adapter | Sends explicit endpoint/descriptor batches and examines batch result fields | NICo REST task tracking is separate from RMS job semantics |
| Firmware updates / NVOS image installs | Async jobs with operation-specific polling interfaces | Submission success is admission, not completion; inventory reads are not universally async |
| gRPC response handling | Domain failures can be returned inside successful transport responses | Inspect overall and per-node status, not just gRPC/HTTP transport success |
| RMS TLS | Plaintext requires both `insecure = true` and `RMS_ALLOW_INSECURE=1`; normal configuration uses TLS | Do not assume a current RMS binary accepts older insecure deployment settings |

[UpdateNode implementation](https://github.com/dsx-ai-factory/nv-rms/blob/98896358b96f6ebc7a684b9e549e2fad3a3830d6/crates/rackmanagementservice/src/api/grpc/inventory_handlers.rs#L254); [Power implementations](https://github.com/dsx-ai-factory/nv-rms/blob/98896358b96f6ebc7a684b9e549e2fad3a3830d6/crates/rackmanagementservice/src/api/grpc/power_handlers.rs#L34); [NICo shelf power adapter](https://github.com/dsx-ai-factory/infra-controller/blob/d84883cf94b632159ab74059ade50b23e4a1e1cf/crates/component-manager/src/rms.rs#L2051); [Plaintext startup gate](https://github.com/dsx-ai-factory/nv-rms/blob/98896358b96f6ebc7a684b9e549e2fad3a3830d6/crates/rackmanagementservice/src/api/grpc/server.rs#L125).

`NodeInfo` carries an opaque node/rack identity, a hardware type or descriptor, and operation-specific BMC/host endpoints. An endpoint includes `interface` (IP/MAC/optional host name), port and credentials. Switch power uses its BMC endpoint; NVOS configuration/image operations use the host/NVOS endpoint. They are different connections even though the BMC is physically inside the same switch.

Do not hard-code credentials, synthetic IDs or illustrative DHCP leases from the course into a real RMS call. The NICo adapter resolves device identity, profiles and endpoints; a modeled BMC endpoint alone does not establish the full RPC's backend support.

## Changes and verification

Updated Flat binding descriptions in the course, cloud explorer, address help, plan export, browser error and AI-skill generator; rebuilt all twelve skill bundles. Tightened the RMS explanation to say **firmware updates and switch-image installs**, rather than implying every firmware/image read returns a job. Updated the public audit to distinguish these implementation findings from the earlier documentation review.

Passed: 14 pinned guided bodies, 43 pinned CRUD templates, 247 simulated request/response schema checks, all nine cloud tree views, twelve skill ZIPs/360 model-specific request bodies, and `git diff --check`. The current-main switch alternate also passes its schema.

No upstream build/test suite was run because this was a read-only interface review. No live NICo/RMS calls, ingestion, power actions, guest boots or hardware qualification were performed. These results establish source/schema alignment, not end-to-end success. The interface audit itself did not publish changes. In the subsequent user-requested publication, course commit `ed52b56d425716de30a6d6a82c41ebe36073e1b1` was pushed and the walkthrough was re-recorded from it. The refreshed recording passed all 75-selection, caption, connector, chapter and playback checks; its source revision is embedded in `recordings/course-walkthrough/recording-report.json`.
