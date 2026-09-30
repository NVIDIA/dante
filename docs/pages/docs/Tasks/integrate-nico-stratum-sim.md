<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# integrate-nico-stratum-sim

Implementation is isolated under `src/dante/tasks/dsx/stratumsim/` and
`src/dante/pkg/dsx/stratumsim/`. The latter's `README.md` documents ownership,
shared API boundaries and the removal checklist. Task names, workspace settings
and checkpoint result fields remain unchanged by this package split.

## Dataset selection and scale

When deployment returns an operator-supplied dataset, this task takes a separate
path and never restores the H100 profile. It verifies the loaded fingerprint
and exact inventory, selects the first physical rack by sorted label unless
`dataset_racks` is supplied (`["*"]` selects every rack), starts only enabled listeners in the selected racks, and
reads their actual Redfish Systems and BMC interfaces. Rack membership follows
`container` links, not electrical `parent` or `feeds` relationships.

The result retains source-inventory gaps and an explicit lab identity
model. For Brickyard, the model treats one compute tray as one lab host,
preserves its source System identity, and derives unique locally administered
MACs, a missing UUID, a serial alias, and a virtual BMC address. MACs/UUIDs do
not depend on YAML order or formatting; BMC addresses encode the unique native
Redfish listener port. Upstream routing uses the separately observed runtime
connection port, which can differ from the YAML port. Duplicate modeled identities fail rather than being
silently reassigned. These identities are served by DANTE's Redfish adapter and
registered in NICo; they are not acquired DHCP leases or physical interfaces.

| Source equipment | Intended destination |
| --- | --- |
| Physical rack | NICo expected rack and linked rack, using a matching configured rack profile |
| Compute tray | One explicitly modeled lab host, with separate NICo expected-machine, DHCP/PXE and Scout evidence |
| NVLink switch tray | NICo switch, not a compute host or DPU |
| Power shelf | NICo power shelf and its rack association |
| Power feeds, busbars, cooling and unsupported infrastructure | Preserved StratumSIM inventory; not fabricated NICo resources |
| Tenant, allocations, VPC/subnet, OS, SSH group and instance | Operator/workload intent created through NICo APIs, not physical fixture data |

The task deploys a separate, non-root dataset router using the NICo runtime
image. It maps only configured virtual BMC addresses from NICo's `Forwarded`
header to inspected simulator pod listeners. Unknown BMCs have no fallback.
GET projections preserve native authentication failures and retain original
System/chassis identity under `Oem.DANTE`; writes pass through unchanged.
One-level `$expand=.` queries fetch the native collection members. The native
NVLink chassis `GBNvlinkSwitch_0` has a NICo-compatible `MGX_NVSwitch_0` alias;
its vendor and model are not changed. Switch and power-shelf serial projections
match their independently registered expected identities.
For Vera Rubin compute trays, DANTE projects the placeholder ServiceRoot product
as `VR NVL72`, retaining `SourceProduct` under `Oem.DANTE`. Otherwise NICo selects
its NVIDIA BlueField driver and incorrectly requests `Chassis/Card1`. The vendor,
native BIOS mutations, and reset operations are not replaced by successful stubs.
The native Vera Rubin profile accepts BIOS Settings writes but never applies
those pending attributes. DANTE therefore overlays only the three attributes
actually accepted by the native Settings API, with an explicit
`Oem.DANTE.BiosEmulation` marker and `PhysicalRebootVerified: false`. Each modeled
host also exposes its own HTTP boot option using NICo's exact MAC formatting.
These are lab compatibility projections, not evidence of physical firmware work.

Dataset inspection uses bounded parallel reads. Transient transport failures on
native GET requests receive bounded retries; mutating requests are not replayed.
Native Redfish GETs also retry a transient 404, observed while an advertised
resource was becoming available. Three failed reads still fail inspection;
missing interfaces or identities are never synthesized to pass this gate.
Expected-record registration, BMC credentials and exploration use batches of
at most 64 records so a full dataset does not share one Forge session deadline.
Expected-record registration reads the complete inventory before any writes,
verifies each batch through exact-ID GETs, and checks a final complete snapshot
for collisions. It does not download all four collections twice per batch or
trust inventory cached from a prior run.
Hardware inspection and endpoint re-exploration each use up to 20 workers.
Inspection logs distinguish `phase=initial-model` from `phase=post-networking`
and include elapsed seconds. Initial inspection is complete. Post-networking
refresh fully re-inspects hosts (their boot NIC configuration changed) and
refreshes every non-host listener and previously observed identity leaf.
Changed identities or missing run-local evidence trigger full inspection.
Identity paths are not restored from saved reports. A counter reset within the
same task attempt is therefore not necessarily a failure retry.
Each endpoint's error-clear call must succeed before its re-exploration call;
independent endpoints can proceed concurrently within the existing batch.
A `NotFound` response from re-exploration means initial discovery has not yet
created that endpoint report. DANTE leaves it to the normal deadline-bounded
enrollment poll; it does not count the endpoint as enrolled or retry an uncertain
write. Other RPC failures remain errors.
The dataset configuration overlay applies this aggressive, bounded NICo profile.
Creation caps are per completed exploration cycle, not concurrent RPC counts:

| Dataset lab setting | Value |
| --- | --- |
| `site_explorer.run_interval` | `5s` |
| `site_explorer.concurrent_explorations` | 200 |
| `site_explorer.explorations_per_run` | 720 |
| `site_explorer.machines_created_per_run` | 500 |
| `site_explorer.switches_created_per_run` | 250 |
| `site_explorer.power_shelves_created_per_run` | 128 |
| `machine_state_controller.controller.max_concurrency` | 200 |
| `machine_state_controller.controller.iteration_time` | `5s` |
| `machine_state_controller.controller.processor_dispatch_interval` | `200ms` |

These are the `dataset_performance_profile: standard` dataset-only defaults,
not proven safe maximums for every installation. They are existing NICo TOML configuration knobs;
no NICo or StratumSIM binary change is required. The overlay updates both the
base and higher-priority site ConfigMaps, validates ownership and unrelated
settings, and performs one NICo API rollout when either configuration changes.
An unchanged retry does not restart NICo. A configuration conflict fails rather
than overwriting concurrent Helm/operator changes. As with the existing dataset
overlay, a later Helm deployment must be followed by integration to reapply it.

The single-host StratumSIM lab keeps its existing **50** machine-controller
workers and default timing. VM workflows, other controllers, replica counts,
resource limits, and object-handling timeouts are unchanged. Changing local code
does not tune an already running deployment. Higher limits do not parallelize
NICo's serial host-creation loop or fix its predicted/stable-ID error. Throughput
still depends on NICo, database and simulator load; these values do not guarantee
five-minute onboarding. Monitor API latency, database waits and CPU throttling
when benchmarking the profile.

Registration verifies each batch by readback; a retry reuses matching records
and rejects conflicting identities rather than overwriting them.
A dataset-scoped Forge session reuses its authenticated connection; other
workflow families retain their per-call behavior. Machine-to-instance-type
associations use verified batches and instance creation reads the paginated
inventory once per pass. A failed run reads current inventory again on retry.
The dataset Redfish router reuses one native TLS connection per downstream
connection for successful reads with the same BMC, upstream endpoint, and
authentication context. It closes it on mutations, errors, identity changes,
or downstream disconnect. It does not cache responses or replay mutations.
Transport failures during instance creation are uncertain outcomes, not HTTP
rejections: dataset recovery observes REST/Core before any compensating action.
Dataset REST machine projection checks use up to 20 workers. Targeted instance
creation uses four workers because NICo REST's synchronous site-workflow wait
has a 50-second deadline, independent of DANTE's HTTP timeout.
For a dedicated-lab load test, select `dataset_performance_profile: stress` in
the integration task YAML (generator option
`--stratumsim-dataset-performance-profile stress`). It raises inventory and
Scout pools to 64 workers and instance writes to 8. It also uses 16 independent
listener-start workers, 32 expected-record writers (racks complete before
devices), and 64 BMC credential writers on the scoped Forge connection.
The stateless Redfish router uses four replicas in stress and one in standard.
The router handles container termination explicitly, stops accepting connections,
and drains bounded in-flight requests instead of waiting for Kubernetes to kill
PID 1 at the end of its termination grace period. Mutations are never replayed.
Each replica validates the same source-pinned routes and forwards native
mutations once. Kubernetes distributes connections across the replicas, reducing
contention in a single Python process; NICo configuration waits for all replicas
to become available before using the router.
DHCP batches use 16 concurrent exchanges multiplexed by transaction ID on one
owned relay socket. Every ACK still passes source, MAC, relay, server, subnet,
and expiry checks; no guessed leases are imported. Standard keeps serial DHCP.
Stress also enables NICo Kea DHCP processing with 16 threads and a bounded
256-packet queue. DANTE validates the configuration with the installed Kea
binary before applying it, preserves a source-bound ownership receipt, and
restores the previous threading block when returning to standard. Tuning runs
before native networking resolves the DHCP pod's address, since a rollout
changes that address. Hooks, subnets, options, and lease authority are unchanged.
Standard retains serial startup and registration. NICo exploration uses
200 concurrent requests, 3,000 explorations per run, and per-run creation caps
of 2,000 machines, 1,000 switches, and 500 power shelves. The machine controller
uses 400 workers; exploration and controller intervals are 2 seconds and
controller dispatch is 50 milliseconds. The generator also raises
`deploy-nico-core.values.nico-api.resources.limits.cpu` to 8 cores for this
profile. The generator configures database budgets in the detached lab through
`prepare-nico-lab-config.stratumsim_dataset_performance_profile: stress` and
site-agent budgets through its Helm values before their first startup. This
avoids resource-change restarts during integration. Integration still validates
and reconciles these budgets for existing workspaces (requests / limits):

| Workload | CPU | Memory |
| --- | --- | --- |
| Core/REST PostgreSQL | 4 / 8 | 8 GiB / 32 GiB |
| Temporal PostgreSQL | 1 / 2 | 512 MiB / 2 GiB |
| Each site-agent | 500m / 2 | 256 MiB / 1 GiB |

The helper validates the owned dataset router and expected workload identities,
rejects custom resource budgets instead of overwriting them, patches Core
PostgreSQL through its operator resource, and waits for StatefulSet rollouts.
After the Temporal database rollout it also requires a successful authenticated
Temporal namespace-list read before restarting the site-agent. This prevents a
healthy-looking agent from missing its one-time inventory schedule registration
while database connections are still recovering. The read retries for at most
two minutes and never modifies Temporal namespaces or workflows.
Replica counts, storage, database parameters and sidecars are unchanged. Database
rollouts cause brief interruptions; existing data is retained. Standard and
single-host runs do not apply these increases. Elevated allocations are retained
when returning to standard: lowering a populated database's memory cap requires
a separate capacity review. A fresh stress deployment reapplies the budgets from
the YAML profile selection; a later independent Helm apply may reset them.
These ceilings require a suitably sized dedicated host and do not establish that
the original Temporal timeout is fixed. The generator
also sets `deploy-nico-core.values.nico-api.terminationGracePeriodSeconds: 30`
instead of the chart's 240-second shutdown allowance. This bounds how long old
API pods can retain gRPC clients while returning `ShuttingDown` rejections.
It can interrupt in-flight calls during rollout and is only appropriate for
this disposable-lab benchmark; standard and other workflow families keep their
existing termination policy. NICo API
admission remains enabled with 256 global and 128 per-client in-flight requests,
1,024 global and 128 per-client queued requests, and a 5-second queue timeout.
Pre-ingestion has a separate NICo scheduler: stress sets
`firmware_global.concurrency_limit: 200` and `firmware_global.run_interval: 2s`
(upstream defaults are 16 workers and 30 seconds). Machine-controller settings
do not change this scheduler. Firmware update policy, reset behavior, and
upload limits are preserved; unsupported simulator operations still return
their actual errors. Ownership receipts restore previous admission and
pre-ingestion settings when switching back to `standard`; unrelated
service-specific limits are preserved.
The generator sets the site-agent Helm value
`envConfig.TEMPORAL_INVENTORY_SCHEDULE: '@every 30s'` (upstream: three minutes),
reducing REST projection delay. This affects all inventory collections and
increases publication load; replicas are unchanged. Apply it before a fresh
deployment, since existing Temporal cron workflows can retain their old schedule.
The stress generator sets one attempt (`max_retries: 1`) and a 1,200-second
enrollment budget, shared with logical-resource/UI verification. Unlike the
standard profile, stress does not extend that budget based on host count or
restart it for the UI phase. Remote SSH operations may take time to unwind;
operators enforcing a strict wall-clock cutoff must stop the benchmark runner.
These are experimental ceilings, not a throughput guarantee. Monitor timeouts,
CPU, database contention, and pod restarts; select `standard` to restore the
original bounded profile.
The profile is scoped to dataset mode, preserves replica counts and all
verification gates, and does not alter StratumSIM binaries or VM workflows.
Shared tenant, allocation, network, OS and SSH-key resources
retain their dependency order. Projection checks require exact expected-machine,
machine and site identities; only reads are retried. Independent instance POSTs
use the verified inventory snapshot, stop scheduling on failure, and let already
in-flight writes finish; a sibling failure does not cancel those requests.
Partial operation evidence is retained in deterministic order.

With simulated dataset host lifecycle enabled, missing instances are reconciled
through REST and Core before creation. A timed-out REST transaction can roll
back after Core has allocated an instance; upstream inventory synchronization
does not recreate that missing REST record. DANTE waits two minutes for a delayed
commit before considering compensation. It requires an exact selected simulated
host/Expected Machine link, instance name, tenant organization, StratumSIM source
label, VPC and diagnostic iPXE script. Both the machine-filtered REST collection
and a lookup of the exact Core instance UUID must establish absence. Ambiguous,
foreign, or valid REST-linked instances are never released. Verified orphans are
released once through Core's `ReleaseInstance` API, then native simulated Scout
handling and Core/REST readiness must complete before a new allocation. Recovery
is capped at 15 minutes per instance and by the enclosing phase deadline.
After an uncertain instance POST, DANTE polls the exact machine's REST/Core
records every five seconds for up to two minutes even if both initially return
empty. Transient observation failures are retried within that window; permanent
errors and conflicting identities still fail. A matching REST record lets that
worker continue the current logical-resource phase without restarting hardware
inspection or enrollment. A subsequently discovered Core-only instance receives
its own two-minute settling window before the guarded compensation above.
No new allocation is attempted just because both APIs are temporarily empty.
This is in-process reconciliation, not a durable phase checkpoint: an unresolved
failure can still trigger a full task retry and fresh inventory verification.

Dataset hosts in Core's assigned initialization, network/storage/extension
configuration, or host-platform configuration phases wait for Core before Scout
enrollment; these phases do not serve Scout boot instructions. If native PXE
rejects a fetch, DANTE bypasses the bulk snapshot once and rechecks the exact
machine ID and BMC identity. A known Core configuration, settled, or tenant-reboot
state defers Scout handling to the next lifecycle pass; unknown states, changed
identities, and actual Scout PXE failures still fail. Neither deferral claims a
successful boot or cleanup. Initial discovery and release/reprovision Scout
boots retain native PXE validation. The diagnostic tenant iPXE script remains
non-booting (`echo` and `exit`); DANTE does not add a fictitious boot command.
After the release-path discovery boot, the dataset Scout adapter sends the
native `RebootCompleted` callback so Core can proceed to cleanup; it does not
wait for Core's fallback reboot timer or directly advance its state.
No database writes, fabricated readiness, or force-deletion of machines is used.
After an uncertain create, one replacement allocation is allowed only following
verified compensation; unknown create/release outcomes are not blindly replayed.
These guards are dataset-only; the standalone single-host workflow is unchanged.

Token refresh is synchronized
without serializing the API requests themselves. Dataset REST requests have a
bounded two-minute timeout to tolerate bulk-write contention; the default
single-host/VM client retains its 30-second timeout. Single-host creation and dry-run
recording remain sequential. Progress logs include elapsed seconds; readiness
logs summarize status counts while the report retains individual resource states.
These changes do not remove native lease-import work or NICo lifecycle waits,
and do not establish a five-minute end-to-end guarantee. No new services, replica
changes, upstream source patches, or task configuration options are required.
Association pagination validates `machineId`, including duplicate detection
across pages; it does not require NICo's deprecated association `id` field.
Other resource collections still require their own `id`.
Dataset Scout passes read the expected-machine links and then fresh machine
snapshots in batches of at most **64 IDs** (24 RPCs for 1,476 machines).
Missing, duplicate, or unexpected IDs fail the pass before Scout actions.
Every host's BMC identity is still checked against its exact expected-machine
link. Snapshots are scoped to one pass, not persisted across retries.
Dataset host reconciliation uses up to 20 workers with one operation sequence
per host and synchronized Scout session storage. Each enrolled host reuses its
own authenticated connection; connections are closed before the shared forward
and when certificates are cleared. Single-host transport lifetime is unchanged.
DHCP preparation for eligible new Scout sessions runs in batches of at most
**64 hosts**, using one ownership-checked SSH/Kubernetes invocation and one
pod-local relay socket per batch. Exchanges remain serialized to avoid bind
conflicts. DANTE imports only verified NICo OFFER/ACK results, deducts time
spent waiting in the batch from lease lifetimes, and verifies all imported leases
with one inventory read per batch. Expired leases are renewed rather than reused.
Dataset lease-list reads have a separate five-minute recovery budget, capped by
the enclosing phase deadline, with 30-second requests and two-second retry delays.
Only transient transport failures and HTTP 408, 429, 500, 502, 503, and 504 are
retried. Authorization, missing-resource, and invalid-response errors fail immediately.
Failed reads log elapsed time, the read error, and a five-second health probe
through the same DANTE/SSH/Service path. This diagnostic does not assume the pod
crashed or restart any pod or shared forward. Successful recovery continues the
current batch without repeating DHCP acquisition or an acknowledged import POST.
Identity and expiry checks still apply after recovery. Exhausted readback reports
the imported batch and verified host counts; it is not mislabeled as a rollout.
The standalone single-host rollout helper and VM behavior retain their existing
timeouts. A workflow resume still retries the integration task, not an exact batch
checkpoint; it reads existing NICo records and live leases before creating work.
For new dataset Scout sessions, lease acquisition uses the enclosing phase
deadline before the one-minute Forge/Scout operation deadline starts. Waiting
for another host's DHCP exchange therefore does not consume the Scout RPC
budget. The verified lease is passed into the existing NICo interface and PXE
checks; the existing DHCP adapter is reused and no extra service or direct
database write is added. DHCP progress separates acquisition (including SSH and
pod execution), native import, and readback durations; Scout sweeps log elapsed seconds.
A failed pass cancels pending work and joins workers before certificate cleanup;
it does not automatically replay mutations. Dry runs remain sequential, and
the standalone single-host path is unchanged. This reduces client-side polling
delay, not NICo's own lifecycle processing time. Logical resources still wait
for the complete managed-device readiness gate.
Power-shelf linkage reads use batches of at most 64 IDs,
within NICo's default 100-ID lookup limit. Long dataset REST runs refresh their
access token before requests; they do not replay mutations after an error.
Dataset integration restores the UI's REST, authentication, and Kubernetes
forwards before hardware inspection, including on checkpoint resume. The UI
can therefore show the actual partially enrolled inventory during a long run.

For a fresh full Brickyard run, generate the workspace with
`--stratumsim-only --stratumsim-dataset-file datasets/brickyard.yaml --stratumsim-dataset-racks '*'`.
DANTE expands the configured, aligned boot and tenant network bases only as
needed for the selected host count (1,476 hosts require a /21 with the current
reservations). It rejects misaligned bases, networks larger than /20, and live
route/NICo overlaps. Default single-host and first-rack behavior is unchanged.
Dataset phase deadlines are at least ten seconds per selected compute host;
this is a timeout budget, not a predicted runtime. Existing loaded network
fingerprints still fail closed on changes: reset an approved disposable pilot
before changing its selection, rather than silently discarding its leases.
Large routing catalogs travel over stdin and use compressed, ownership-checked
ConfigMaps, avoiding command argument and last-applied annotation limits.
The dataset router uses a 1,024-connection accept backlog, performs TLS
handshakes in connection workers, and supports HTTP keep-alive. A stalled TLS
client or TCP readiness probe must not block other equipment's connections.

For a complete selected Vera Rubin rack, DANTE adds the separate
`DANTE_STRATUMSIM_VRNVL72_18_9_4` profile (18 compute trays, nine switches, four
power shelves). Existing GB200/GB300 profiles are unchanged. All three roles
retain the fixture's NVIDIA vendor; DANTE does not mislabel shelves as LiteOn
to satisfy a component-manager driver. Other dataset rack profiles currently
fail before registration rather than inheriting an incompatible profile.

DANTE uses `AddExpectedRack`, `AddExpectedMachine`, `AddExpectedSwitch`, and
`AddExpectedPowerShelf`, then reads back every identity and rack association.
IDs are stable across retries, and metadata carries the equipment label and
dataset fingerprint. Existing conflicting or unowned records fail closed;
the batch is create-or-confirm, not replace-all. Readback accounts for NICo's
uppercase MACs, unordered metadata labels, and omitted legacy Host NIC role.
Credentials are submitted through NICo APIs and excluded from reports.

Before changing NICo's site-wide proxy, DANTE inventories all expected BMCs.
Existing single-host StratumSIM records require an exact MAC/serial match to a
live DANTE-owned simulator Service and receive explicit pass-through routes.
Unmodeled physical, switch, or power-shelf BMCs block the switch. The selected
router is persisted in NICo's config alongside the additive rack profile, so
an API restart does not silently discard routing; DANTE waits for the Forge
listener and reapplies the runtime setting. The independent `create_machines`,
`create_switches`, and `create_power_shelves` settings are enabled for the
verified simulator inventory. This restarts NICo API when its
configuration changes, but does not modify MicroK8s networking or vmctl.

If the exact default lab RMS Service (`rms-api-server` in `rack-manager`) does
not exist, the dataset overlay temporarily comments out its `rms.api_url` with a
DANTE receipt. NICo otherwise retries an optional slot/tray lookup for every
inserted host, delaying the entire ingestion pass. Custom RMS URLs and existing
Services, including unhealthy ones, are never suspended. Reconciliation restores
the original line when that Service exists. This permits inventory ingestion;
it does **not** provide rack/component-manager operations, use mock backends,
or establish readiness. Those operations still require a compatible RMS or
NSM/PSM deployment and simulator protocol support.

Expected registration and discovery requests are now implemented. Results
separately report `expected_verified`, `managed_verified`, and `ui_verified`;
registering a record never sets the latter two to true. Expected rack components
can appear in the REST/UI rack collection before managed-device enrollment,
with unknown hardware/operation fields. This is not healthy usable capacity.

With `simulate_host_lifecycle: true`, DANTE adds an independent `host-boot`
interface for each selected compute tray, preserving the complete equipment
document. The dedicated host network and transit retain their ownership and
overlap checks. Dataset DHCP uses a short-lived DANTE client inside the owned
pod because the native UDP renew path retains a socket after each request.
The client validates a real NICo DHCP OFFER/ACK, imports that lease through
`/api/v1/management-networks/{network}/leases/import`, and reads it back with
source `external_import`. It never invents a lease or writes to NICo's database.
NICo interface ownership must agree with the imported address and native PXE
validation must pass before Scout enrollment.

Every host has a separate Scout certificate/session, source-derived product,
ARM architecture and modeled MAC. The task waits for all selected compute
hosts to become `Ready` (or retain an existing `Assigned/Ready` state) and all
selected switch/shelf IDs to be linked. It then creates shared logical
resources, associates all selected hosts with the instance type, reserves the
selected compute count, and optionally creates one targeted instance per tray.
REST machine identity, rack-component identity/BMC links and each logical
resource's status are verified separately. Report fields `dataset_ui.resources`,
`dataset_ui.instances` and `dataset_ui.statuses` retain the IDs and observations.

Logical-resource reconciliation follows all API pages and rejects repeated
identities. Reusing a dataset allocation requires its reserved count to match the
selected machines; adding rack labels alone does not resize an existing network
or allocation. Tenant-owned raw iPXE OS definitions are site-independent and
remain visible in the tenant Configuration view without invented site links.

Final dataset rack verification reads five component-rich racks per page to
stay below Flow response-size limits, follows every page, and rejects repeated
rack IDs. Component identity uses the REST `id` field (legacy `componentId` is
accepted only when absent or consistent). HTTP-200 error envelopes and malformed
responses fail verification immediately. Pending inventory and transient read
errors are logged on every retry, with a separate five-minute verification
deadline rather than the dataset-size-scaled onboarding timeout. This validates
inventory identity and BMC links, not component operational health.

Each phase has its own bounded timeout. Resume reloads the deployment's recorded
workspace file and rejects a changed SHA. Unselected equipment is not enrolled;
loading all 2,967 Brickyard records does not mean all 82 racks were onboarded.
Rack/switch/shelf **operational** lifecycle still requires the matching component
managers. `managed_verified` means inventory links and host readiness, not
certification of every rack operation. `validate-nico` only proceeds to its
normal health checks after the integration's managed and UI gates pass.

Do not warm-destroy a dataset namespace while NICo uses its router: shared-proxy
detachment and expected-record lifecycle cleanup must be completed first.
The namespace teardown guard refuses deletion while NICo's persisted proxy
still points to that namespace.

## Single-host integration

Connects NICo Site Explorer to the DANTE-owned StratumSIM DGX H100 Redfish
listener. The task observes the simulator's BMC MAC and chassis serial through
the private control-API tunnel, registers the corresponding credential through
NICo Forge, and registers or updates the Expected Machine through Forge's
supported APIs. DANTE waits for Site Agent to project that exact record through
NICo REST; Site Explorer reads Redfish
directly from the in-cluster Service, links the discovered Core Machine, and
NICo projects that Machine through REST for the UI. The task waits for both the
Core link and the exact REST Machine detail before succeeding. It never writes
the StratumSIM Machine or Expected Machine directly into PostgreSQL.
Expected Machine registration uses a deterministic 32-character-compatible
alias because the deployed NICo database may have that limit even when Forge's
request validator accepts longer values. The dedicated Redfish sidecar exposes
the same alias to NICo; DANTE retains the full upstream serial in its result.
Matching both representations avoids the `SerialNumberMismatch` health alert
that prevents allocations without changing the NICo database schema.

The task re-establishes the private StratumSIM endpoint forward from the
`deploy-nico-stratum-sim` result before reading that identity. This makes a resumed
workflow independent of process-local SSH tunnel state from the original run.
REST and Keycloak forwards are created only for DANTE's controller-side API
client. Site Explorer does not use them; it reaches
`stratumsim.stratumsim.svc.cluster.local:10000` inside MicroK8s.

REST projection is asynchronous. DANTE retries observations of the exact
Expected Machine ID without replaying registration or deleting the machine.

After Machine discovery, the same authenticated session creates or reuses the
logical records needed by the NICo UI: the current Tenant context, its Tenant
Account, an Instance Type associated with the discovered Machine, compute and
IP Allocations, the provider IP Block and derived Tenant IP Block, Ethernet and
flat VPCs, a Subnet, a diagnostic raw-iPXE Operating System, an empty SSH Key
Group, and an optionally targeted Instance. All writes go through documented
NICo REST endpoints. StratumSIM remains the source of physical inventory; it
does not synthesize NICo tenant or workload objects. Racks are shown only when
NICo discovery reports them, while audit and task collections are natural
records of these NICo API workflows.

Targeted instance creation sends only `machineId`, not `instanceTypeId`:
NICo requires these placement selectors to be mutually exclusive. The Machine
remains associated with the Instance Type and its compute allocation. In the
UI, select the Tenant perspective to view tenant-owned instances and networks.

The client waits for each parent VPC to become `Ready` before creating dependent
resources. The task then continues simulated Scout reconciliation through
instance provisioning and reads back every created resource by its exact ID.
Success requires `Ready` resources, `Registered` allocations, and a `Synced`
SSH Key Group, not merely successful POST responses. The task logs the observed
statuses and fails on timeout without rewriting NICo state to mark success.
`discovery_timeout_seconds` is applied independently to discovery/enrollment
and, after that succeeds, to logical-resource creation/readiness. For example,
`1200` allows up to 20 minutes per phase, not 20 minutes shared across both.
Timeout errors identify the phase and include the last observed readiness
state. Retries reuse existing resources. After verifying the exact linked
machine and BMC identity, Scout reconciliation leaves `Ready` and
`Assigned/Ready` machines alone; it does not repeat enrollment or validate a
tenant PXE response as a Scout boot. Initial enrollment still validates native
DHCP and PXE. REST Machine linkage also accepts `InUse` on retry so an existing
instance does not prevent reconciliation. Instance reuse still validates the
tenant and exact target Machine, and final resource readiness checks still apply.
Native PXE receives the UUID observed from StratumSIM's System resource.
After a simulator pod replacement, DANTE waits for the private API forward to
reconnect and restores the initial Redfish profile only if both simulator and
network catalogs are empty. Existing native equipment and leases are preserved.
The DANTE pod-local adapter maintains simulated BIOS and Host Interface state
for the native support-only DGX profile. Authenticated NICo PATCH requests
change the subsequent GET representation, including both AMI and Viking
lockdown attributes; unsupported attributes are rejected. On recovery, DANTE
may reapply the exact lockdown-disable operation NICo is already polling for
through Forge's `Lockdown` API. It never edits the machine's lifecycle state.
The adapter also accepts authenticated AMI/Viking `Bios.ChangePassword`
requests, validates the old simulated password, and retains only an in-memory
digest. It does not expose password material through Redfish or task results.
The unmodified simulator can retain its UDP relay socket after a failed DHCP
exchange. Only the specific address-in-use error triggers an ownership-checked
restart of the StratumSIM pod, followed by the normal bounded task retry.
That clears in-memory simulator state; it does not delete NICo machines,
interfaces, or networks, restart MicroK8s, or change vmctl resources.

A DANTE-owned DHCP compatibility sidecar listens on pod loopback port 1067.
It forwards only the configured simulated MAC to NICo's ready DHCP endpoint,
using the second reserved address in the dedicated host subnet as its relay.
It narrows NICo's known four-byte PXE discovery-control value to the one-byte
encoding required by native StratumSIM and adds the PXE vendor terminator.
NICo still issues every lease; server identifiers, assigned addresses, and
expiry evidence are preserved. The adapter does not alter other DHCP clients
or the NICo DHCP deployment. The separate dataset stress profile can tune
NICo's DHCP threading as described above. No simulator source patch, host
firewall rule, or database write is involved.

The task must run after `deploy-nico-stratum-sim` and the NICo control plane.
The separate workflow contains no Machine-a-Tron tasks. It uses internal NICo and SSH
clients, short-lived Vault-issued mTLS credentials, and emits no BMC password.
Before enabling discovery it reconciles the three site-wide Vault credentials
that NICo validates as preconditions: the BMC rotation target and the host and
DPU UEFI defaults. Their lab values are streamed through SSH and Kubernetes
stdin and are not written to commands, logs, or task results. The site-root
password must differ from the simulated factory BMC password.
After the BMC proxy is active, the task clears any prior failure for only the
configured simulator endpoint through Forge's `ClearSiteExplorationError` RPC,
then calls Forge's `Lockdown` RPC for that BMC. This lets NICo perform the
Redfish changes its Site Explorer requires before it will associate the
Expected Machine. The task then requests re-exploration through NICo REST.
These are NICo API operations; DANTE does not patch StratumSIM state directly.
The separate workflow explicitly enables `prepare-nico-lab-config.stratumsim_bmc_proxy`; its lab worktree sets
`site_explorer.allow_changing_bmc_proxy = true`; without that explicit lab-only
opt-in, NICo correctly rejects the Forge dynamic setting with
`PermissionDenied`.

## Parameters

| Dataset parameter | Type | Default | Description |
| --- | --- | --- | --- |
| `dataset_racks` | list of strings | first sorted physical rack | Exact rack labels or `["*"]` for all racks; ignored by the unchanged single-host path. Dataset mode sizes aligned network bases to fit selected hosts. Unselected equipment stays loaded but is not onboarded. |

With `simulate_host_lifecycle: true`, the internal NICo client emulates scout
hardware discovery, discovery completion, simulated cleanup, and reboot completion
for the exact linked StratumSIM identity. StratumSIM itself performs external
DHCP and PXE fetch validation through its native APIs. DANTE creates or reuses
one dedicated `HOST_INBAND` segment through Forge, checks lease MAC/IP against
NICo, and requires `boot_fetch_validated` before enrollment. A DANTE-owned
Multus bridge/static-IPAM attachment and exact return route preserve the
simulated source IP without changing Calico or vmctl networks. This mode
currently requires a dedicated single-node Linux lab.
The native StratumSIM container runs as UID 0 with `NET_ADMIN` and
`NET_BIND_SERVICE`; all other capabilities are dropped and privilege escalation
stays disabled. The DHCP compatibility sidecar uses UID 0 with only
`NET_BIND_SERVICE`; Redfish proxies remain non-root. No host networking or
privileged container is required.
It also requires Calico's existing address detection to be
`kubernetes-internal-ip`; `first-found` is rejected before network mutations
because it can select the new bridge as the node address. The client does not
change this cluster-wide setting.
Transit must be a link-local IPv4 /30 (default `169.254.254.252/30`).
MicroK8s includes global bridge addresses in API certificate detection; adding
or removing one can regenerate certificates and restart all containers.
Link-local transit avoids that trigger without disabling certificate management.
An existing connected link-local /16 is allowed, but specific overlapping routes
or assigned transit addresses are rejected. The simulated host subnet is unchanged.
Anonymous discovery returns the machine-scoped certificate used for
scout updates. NICo performs the resulting state transitions and
promotes its predicted host ID through the normal discovery API. This mode
uses a reproducible, explicitly simulated, self-signed EK certificate for the
lab discovery contract; it does not register a trusted TPM CA or claim hardware
attestation. Physical boot, storage erasure, and workload execution are not
performed. Unsupported measurement, validation, or firmware actions fail
explicitly instead of reporting success. VM lifecycle and Machine-a-Tron are
not required by this mode.

| Parameter | Type | Default | Required | Description |
|---|---|---:|:---:|---|
| `skip` | boolean | `false` | No | Skip the integration when `true`. |
| `simulate_host_lifecycle` | boolean | `false` | No | Explicitly emulate the scout protocol for this StratumSIM host. |
| `host_dhcp_relay_address` | string | `198.18.0.1` | No | First usable address of the dedicated host CIDR; never an admin/OOB gateway. |
| `host_network_cidr` | string | `198.18.0.0/24` | No | Canonical non-overlapping IPv4 /20 through /28 for native host leases. Dataset mode expands an aligned base when needed. |
| `dataset_performance_profile` | string | `standard` | No | Dataset-only `standard` or experimental `stress` concurrency profile. Stress requires an equipment dataset and a dedicated lab. |
| `host_transit_cidr` | string | `169.254.254.252/30` | No | Link-local IPv4 /30 for the single simulator's secondary interface; globally scoped ranges are rejected. |
| `source_path` | string | none | Yes* | Unified NICo checkout used to validate the deployed REST OpenAPI contract. May be supplied by the earlier `configure-nico` result. |
| `site_name` | string | none | Yes | Exact NICo REST Site that owns the simulator Expected Machine. |
| `api_base_url` | string | Visualizer NICo REST local endpoint | No | Optional direct NICo REST base URL. |
| `api_token_url` | string | Visualizer Keycloak local endpoint | No | Optional Keycloak token URL. |
| `api_client_id` | string | NICo UI development-auth client ID | No | Provider-admin service-account client ID. |
| `api_client_secret` | string | NICo UI development-auth client secret | No | Provider-admin secret; may also be supplied with `NICO_STRATUMSIM_API_CLIENT_SECRET`. |
| `api_organization` | string | NICo UI organization | No | Organization used in NICo REST paths. |
| `api_insecure_skip_verify` | boolean | `false` | No | Permit an explicitly trusted lab REST endpoint with a self-signed TLS certificate. |
| `bmc_ip_address` | string | `192.168.50.250` | No | Static address inside the generated lab OOB network. |
| `bmc_username` | string | `root` | No | Simulated factory BMC username. |
| `bmc_password` | string | `0penBmc` | No | Simulated factory BMC password; treated as secret configuration. |
| `site_root_username` | string | `root` | No | Lab-only username for NICo's site-wide BMC rotation credential. |
| `site_root_password` | string | `NicoSiteRoot1` | No | Lab-only site BMC rotation password; must differ from `bmc_password` and is treated as secret. |
| `uefi_username` | string | `admin` | No | Username for the required host and DPU UEFI defaults. |
| `uefi_password` | string | `bluefield` | No | Non-empty lab-only host and DPU UEFI password; treated as secret. |
| `stratumsim_namespace` | string | `stratumsim` | No | DANTE-owned simulator namespace. |
| `stratumsim_service` | string | `stratumsim` | No | Simulator ClusterIP Service. |
| `stratumsim_redfish_port` | integer | `10000` | No | Simulator HTTPS Redfish Service port. |
| `stratumsim_simulator_label` | string | `nico-dgx-h100` | No | Simulator whose Redfish identity is registered. |
| `poll_interval_seconds` | integer | `5` | No | Linkage observation interval. |
| `discovery_timeout_seconds` | integer | `600` | No | Independent timeout in seconds for each phase: discovery/enrollment, then logical-resource creation/readiness. Dataset mode uses at least ten seconds per selected compute host. |
| `recreate_linked_machine` | boolean | `false` | No | One-time recovery that force-deletes the currently linked simulated Machine through NICo Forge before rediscovery. Leave disabled during normal idempotent runs. |
| `populate_ui_data` | boolean | `true` | No | Create or reuse the complementary logical UI inventory through NICo REST. |
| `create_instance` | boolean | `true` | No | Create a targeted Instance on the StratumSIM-discovered Machine. |
| `resource_prefix` | string | `dante-stratumsim` | No | Stable prefix used for idempotent exact-name API reconciliation. |
| `ip_block_prefix` | string | `10.250.0.0` | No | Network-aligned site IPv4 prefix created through NICo. |
| `ip_block_prefix_length` | integer | `24` | No | Site IPv4 block prefix length. |
| `subnet_prefix_length` | integer | `28` | No | Tenant allocation and Subnet prefix length. |

## Results

| Field | Description |
|---|---|
| `site_id` | Exact NICo REST Site ID used for onboarding. |
| `expected_machine_id` | REST-owned NICo Expected Machine ID. |
| `machine_id` | NICo REST Machine ID consumed by the UI. The task fails if exact detail lookup does not succeed. |
| `core_machine_candidate_id` | Machine ID linked to the Expected Machine in NICo Core. |
| `bmc_mac_address` | BMC MAC observed from StratumSIM Redfish. |
| `bmc_ip_address` | Static lab OOB address registered with NICo. |
| `chassis_serial_number` | Chassis serial observed from StratumSIM Redfish. |
| `expected_serial_number` | NICo-compatible Expected Machine serial or stable alias. |
| `explored_endpoint_address` | NICo endpoint linkage proving Redfish discovery. |
| `bmc_proxy` | In-cluster StratumSIM Redfish target configured in NICo. |
| `created` | Whether this run created the Expected Machine. |
| `tenant_id` | Current NICo Tenant used for tenant-owned resources. |
| `tenant_account_id` | Provider-to-Tenant account reconciled through NICo. |
| `instance_type_id` | Instance Type associated with the discovered Machine. |
| `compute_allocation_id` | Compute Allocation for the Instance Type. |
| `ip_block_id` | Provider Site IP Block. |
| `ip_allocation_id` | Tenant network Allocation. |
| `tenant_ip_block_id` | Derived Tenant IP Block returned by NICo. |
| `vpc_id` | Ethernet-virtualizer VPC used by the Subnet. |
| `subnet_id` | Tenant Subnet. |
| `flat_vpc_id` | Flat VPC used for zero-DPU automatic networking. |
| `operating_system_id` | Diagnostic raw-iPXE Operating System. |
| `ssh_key_group_id` | Empty operator SSH Key Group. |
| `instance_id` | Optional targeted Instance. |
| `created_resources` | Per-resource map distinguishing newly created records from exact existing records reused during resume. |

## Example

```yaml
tasks:
  integrate-nico-stratum-sim:
    source_path: /home/username1/nico/infra-controller-fork-dante-lab
    site_name: nico-workspace-1-lab
    bmc_ip_address: 192.168.50.250
    stratumsim_redfish_port: 10000
    populate_ui_data: true
    create_instance: true
    resource_prefix: nvidia-ai-dc-001
    ip_block_prefix: 10.250.0.0
    ip_block_prefix_length: 24
    subnet_prefix_length: 28

workflows:
  deploy-nico:
    - deploy-nico-stratum-sim
    - deploy-nico-core
    - integrate-nico-stratum-sim
```

## Native DHCP domain prerequisite

DANTE creates the dedicated `HOST_INBAND` segment through NICo's API with the
domain ID of the NICo network containing the simulator's BMC address. The exact
domain is checked through NICo's API; other site and reverse-DNS domains are
not selected. Missing or ambiguous BMC networks fail closed.
An existing segment without a domain link is rejected:
NICo can allocate its interface an IP but cannot serve its DHCP record. DANTE
does not repair this by editing the database or deleting the attached machine.
