# Public-source accuracy audit

Reviewed October 24, 2026 (America/Los_Angeles).

## Result and scope

The course's 118 workbench operation definitions and all 343 stored schemas exactly match the publicly accessible NVIDIA Infra Controller specification at the captured lab commit `956544eb66ab86b60df9452d9ec649a711f82304` (API `2.0.0`, SHA-256 `2096eb1db2c1767f6b6c9b7e463b7fea04dbcc6b36293527365694b27a8e74d0`). The audit found and corrected substantive Flat-networking errors, hardware-reference ambiguities, lab-address inconsistencies, and historical observations presented as current. The pinned API contract was preserved deliberately.

Reviewed all twelve course steps; shared hardware/component explanations; hardware and cloud diagrams; API templates and simulated responses; capstone exports; installation runbooks; twelve generated AI skill folders/ZIPs; the three-host lab documentation/configuration; and the walkthrough source/transcript. The separately exported capability matrix was checked for consistency with the management-versus-guest-execution boundary. The original starter PDF and external historical design documents remain reference inputs, not authoritative public product specifications.

This review downloaded public sources and ran offline/browser tests. It did not change infrastructure, contact lab API endpoints, perform ingestion, boot guests, or validate physical hardware. A schema pass proves request/response shape, not deployed backend support or readiness.

A subsequent fresh-clone review checked the actual interfaces and handlers, corrected the Flat segment-binding requirement, and identified NICo/RMS client revision drift. See [INTERFACE_SOURCE_AUDIT.md](INTERFACE_SOURCE_AUDIT.md).

Machine-readable provenance, source URLs/digests and the complete operation-difference list are in [assets/public-source-audit.json](assets/public-source-audit.json).

## Corrections applied

| Area | Finding | Correction |
| --- | --- | --- |
| Flat instance requests | Templates omitted `autoNetwork: true`. Omitting `interfaces` alone is insufficient. | Workbench examples, capstone exports and AI skill requests now set `autoNetwork: true` and omit explicit interfaces, secondary VPCs and DPU extension deployments. |
| Flat eligibility | The simulated baseline allowed Flat instances on its three managed-DPU hosts. Public allocation rules require eligible zero-DPU/NIC-mode hosts and operator-prepared `HostInband` segments with no conflicting VPC binding. | The browser now rejects that unsupported baseline combination. Flat remains a documented alternative; it does not silently convert a managed host or invent a fourth host. |
| Flat diagram and isolation | The alternate attachment tree still showed a managed DPU/Port0/Port1 path and implied normal overlay/policy behavior. | Flat shows the host data NIC and host connection, with no managed-DPU branch. The descriptions assign routing/firewall enforcement to the operator-managed underlay. An NSG association is a policy record, not proof of enforcement. |
| Routing profiles | Generic text could suggest named FNN routing profiles apply to every network model. | Flat and Ethernet Virtualizer descriptions distinguish their connectivity from FNN-only routing-profile fields. |
| Hardware connector definitions | Switch definitions reused a BlueField QSFP112 definition for NVLink, and switch/shelf firmware text reused a BlueField-specific stack description. | NVLink gets its own passive-backplane explanation; the diagram uses schematic fabric contacts rather than a claimed QSFP port bank. Switch BMC, NVOS Ethernet management and RJ45 RS232 serial roles are distinguished. Firmware explanations are hardware-specific. |
| Service responsibilities | Broad DSX wording could obscure which service owns the shown APIs. | The course identifies NVIDIA Infra Controller as its DSX Services control plane and REST API target; RMS is a separate gRPC hardware backend. DPF provisioning remains a separate responsibility. |
| RMS completion semantics | Treating all RMS operations as asynchronous would be inaccurate. | Teaching now distinguishes synchronous RMS power results from firmware/switch-image jobs, and both from the NICo REST task IDs returned by this course's rack action. Inspect per-node results, not transport success alone. |
| Lab addressing | Browser host-admin addresses and DPU loopbacks differed from the profile labels shown beside the diagram. | Fixture host admin addresses now use `.5`, `.6`, `.7` on `192.168.49.0/24`; fixture DPU loopbacks use `.240`, `.241`, `.242` in the displayed pool. Management endpoint IPs remain illustrative DHCP leases. Old browser scenario state is reseeded; learner progress is separate. |
| Shelf identity | The guided shelf manufacturer was Delta while the accompanying reference dataset selected LiteOn. | The example now uses LiteOn; instructions still require the actual discovered serial/vendor and release-compatible RMS driver. |
| Host ingestion | Declaration alone could be mistaken for sufficient authentication/trust. | Explicitly require working first-contact BMC credentials/credential source and the configured trust policy. Keep secrets outside the browser and distinguish Expected declarations, discovery, validation and readiness. |
| Architecture and capacity | ARM64 and 8 GB could be read as universal NICo or production DGX requirements. | They are now explicitly lab examples; actual architecture, capacity and SKU come from inventory. |
| Vocabulary | WISB/WIRI could look like additional formal API types. | They are qualified as workshop mnemonics; Expected inventory and SKU validation remain distinct concepts. |
| Evidence freshness | Some source/capability prose described the old assessment as current. | It is now labeled as a dated historical capture. No new live deployment claim is made. |

## Public-version compatibility

Public Infra Controller main was retrieved at `d84883cf94b632159ab74059ade50b23e4a1e1cf`; public RMS main at `98896358b96f6ebc7a684b9e549e2fad3a3830d6`. Both are retrieval-time source identities, not claims about a later remote head.

Although both Infra Controller specifications advertise API version `2.0.0`, current public main differs in 46 of the 118 stored operation definitions and 82 of the 343 stored schemas. Many differences are description, filter or response updates; identical version strings do not guarantee identical request contracts.

Important examples:

- Current `ExpectedSwitchCreateRequest` requires at least one `nvosInterfaces` entry. The pinned lab schema has `nvosMacAddresses` and no `nvosInterfaces` property. The switch step and AI skill explain this difference. Do not send the pinned legacy example to a newer deployment without its matching contract.
- Current Expected Rack creation no longer requires `rackProfileId` in the REST schema; profile derivation can use an Expected Rack Group. The captured lab schema requires it. The Expected primer now qualifies the requirement by version.
- The bulk Expected Rack operation ID is now `replace-all-expected-rack-legacy`; its HTTP method/path still exist. This is an operation-ID rename, not evidence that the old HTTP route vanished.
- Current Subnet creation requires `ipv4BlockId`, while the pinned schema admits its older IPv4/IPv6 shape. The course's IPv4 example already includes `ipv4BlockId`.
- Current VPC Prefix creation admits an explicit prefix alternative and no longer requires `prefixLength` in all cases. The course's prefix-length example remains valid.

All fourteen guided request bodies and 43 workbench body templates were also checked against current public schemas. The identified current-schema exception is Expected Switch creation (`nvosInterfaces` required). This is documented release targeting rather than silently claiming current-main compatibility. All examples continue to validate against their public pinned contract.

Use the deployed revision/specification before executing writes. A public documentation update is not authorization to upgrade the instructor's live stack or to regenerate its contract from an unrelated source revision.

## Step-by-step review

| Course step | Public-source alignment | Scope or release qualification |
| --- | --- | --- |
| Install the Simulation Lab | Public DSX catalog separates Infra Controller, RMS and other services. | DANTE workspace commands, ARM64 prerequisites and `--source-stack` are lab-runbook inputs, not universal NICo installation requirements. No deployment was run in this audit. |
| Inspect Sites & Hardware Inventory | Sites and discovered endpoints establish the correct provider/tenant/site scope. | A three-host diagram and historical inventory do not prove current service health or import a separate simulator dataset into a VM-backed site. |
| Ingest Compute Hosts | Expected Machine identity, credentials, DHCP discovery, DPU pairing, Scout/validation and managed-host readiness follow public ingestion material. | Normal automatic ingestion assumes the site's trust/authentication policy is prepared. No universal approval REST endpoint is invented. RMS enrichment is not inventory ownership. |
| Inspect BlueField DPUs & Network Interfaces | Host association, DPU OS versus BMC, management versus data, and PF/VF distinctions are retained. | These are inspection calls, not NIC-configuration or DPF-install APIs. B3220 dual 200GbE rates are a named physical reference, not simulator throughput. |
| Ingest NVLink Switches | NVLink fabric, Ethernet ToR and the switch BMC/NVOS management paths are separate. | Pin-specific Expected Switch fields are distinguished from current public `nvosInterfaces`. Use the BMC-discovered serial and a supported topology/backend. |
| Ingest Power Shelves & Control Rack Power | Intended shelf inventory, internal BMC/PMC, external DC distribution and observed state agree with public references. | Shelf readiness does not certify electrical delivery. RMS driver/vendor support and NICo task results remain required. Power actions are operational concepts introduced alongside Day 0 ingestion. |
| Validate Infrastructure Inventory | Expected-versus-observed reports and task results are distinct from registration and health. | An empty diff/task list alone is insufficient readiness evidence. Rack-specific reads need the actual discovered rack ID. |
| Map Your Platform to DSX Services | Provider, tenant, Tenant Account, site and platform ownership are distinct. | Organization URL scope is not a tenant UUID. The platform owns its database and application readiness. |
| Define Instance Types & Allocate Tenant Capacity | Instance Type, machine association, tenant compute allocation and derived IP space follow the public API workflow. | Compute constraints count machines; IP constraints express prefix length. Use observed capability values and authorized available hosts. |
| Create Tenant VPCs & Networks | FNN uses VPC Prefixes; Ethernet Virtualizer uses IPv4 Subnets; Flat follows its separate host-inband path. | Ready declarations do not establish routing/ACL delivery. Live simulator support is profile-specific, and Flat is not available on this three managed-DPU baseline. |
| Register OS Definitions & SSH Key Groups | Templated iPXE definitions, required artifacts/parameters, one target site, public-key groups and synchronization follow public material. | ARM64 artifacts are this lab's choice. An OS/key API record does not prove boot, cloud-init or SSH. |
| Provision Tenant Instances & Integrate Your Platform | Returned IDs, capacity/network/OS/access dependencies and distinct infrastructure/application checks follow public call flows. | Real guest/bootstrap, HTTP, storage and DNS checks require their owning executable backend/integration. Flat exports now include its required flag and prerequisites. |

Day 0 discovery/validation/ingestion and Day 1 configuration/provisioning match the public lifecycle headings. The current course is not a complete Day 2 operations syllabus; health, power and cleanup concepts do not constitute full maintenance, upgrades and tenant-transition coverage.

## Public references

- [NVIDIA DSX catalog](https://docs.nvidia.com/dsx/)
- [NICo lifecycle](https://docs.nvidia.com/infra-controller/documentation/overview/day-0-day-1-day-2-lifecycle)
- [NICo scope and boundaries](https://docs.nvidia.com/infra-controller/documentation/overview/scope-and-boundaries)
- [Ingesting hosts through REST](https://docs.nvidia.com/infra-controller/documentation/provisioning-day-0/ingesting-hosts-rest-api)
- [NICo and RMS integration](https://docs.nvidia.com/infra-controller/documentation/architecture/backends/rms)
- [RMS inventory](https://docs.nvidia.com/rms/documentation/operations/inventory)
- [RMS power RPCs](https://docs.nvidia.com/rms/documentation/operations/power-control)
- [RMS firmware operations](https://docs.nvidia.com/rms/documentation/operations/firmware)
- [RMS switch operations](https://docs.nvidia.com/rms/documentation/operations/switch-management)
- [RMS hardware compatibility](https://docs.nvidia.com/rms/documentation/reference/hardware-compatibility-list)
- [NICo Flat VPCs and zero-DPU hosts](https://docs.nvidia.com/infra-controller/documentation/operations-day-2/managing-vp-cs/flat-vp-cs-and-zero-dpu-hosts)
- [Templated iPXE OS definitions](https://docs.nvidia.com/infra-controller/documentation/configuration-day-1/templated-i-pxe-operating-systems)
- [BlueField interfaces](https://networking-docs.nvidia.com/bf3dpu/supported-interfaces)
- [B3220 dual-200GbE reference](https://docs.nvidia.com/enterprise-reference-architectures/hgx-ai-factory-h100-h200-b200/latest/networking-hardware.html)
- [DGX GB hardware](https://docs.nvidia.com/dgx/dgxgb200-user-guide/hardware.html)
- [DGX GB network and management connectors](https://docs.nvidia.com/dgx/dgxgb200-user-guide/networking.html)
- [Public pinned API specification](https://github.com/dsx-ai-factory/infra-controller/blob/956544eb66ab86b60df9452d9ec649a711f82304/rest-api/openapi/spec.yaml)
- [Public API specification at audit main](https://github.com/dsx-ai-factory/infra-controller/blob/d84883cf94b632159ab74059ade50b23e4a1e1cf/rest-api/openapi/spec.yaml)
- [RMS power implementation at audit main](https://github.com/dsx-ai-factory/nv-rms/blob/98896358b96f6ebc7a684b9e549e2fad3a3830d6/crates/rackmanagementservice/src/api/grpc/power_handlers.rs)

### Documentation discrepancy handled

The NICo/RMS integration overview groups power with job-based operations, but RMS's operation-specific power reference and public implementation return synchronous per-node results; the batch response's `job_id` is empty. The course follows the RPC-specific contract and implementation and treats NICo's separate REST task reporting independently. This review did not modify upstream documentation. The later source review also found that the Flat guide overstates HostInband binding requiredness: shared segments may be unbound, while existing bindings must match the requested Flat VPC. The course and skills now follow the implementation.

## Validation evidence

- Exact public-pin digest, all 118 operation definitions and all 343 schemas matched.
- Fourteen guided bodies and 43 CRUD body templates passed pinned schema/format validation.
- 247 simulated request/response body checks passed the pinned schemas, including error cases.
- Twelve AI skill ZIPs and 360 model-specific bodies passed archive, schema, placeholder, shell and mock-execution checks.
- The full twelve-step browser walkthrough, guided requests, error scenarios, progress and mobile layout passed without lab requests.
- Cloud trees, responsive geometry, direct/keyboard selection, model-aware requests and fixed arrow relationships passed.
- Hardware timelines, per-step numbering, description/component correlation and profile address explanations passed.
- All 22 component-reference links across twelve public pages, including their heading anchors, were checked successfully.

The walkthrough was subsequently re-recorded from published course commit `ed52b56d425716de30a6d6a82c41ebe36073e1b1`, including the interface-source corrections; its recording report verifies selected workflows, caption placement and zero executed API requests. It demonstrates browser interaction, not successful live ingestion or guest provisioning. The original audit was read-only toward external services; the later GitHub and video publication was explicitly requested separately.
