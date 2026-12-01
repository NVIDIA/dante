# DSX workshop integration

The course frontend lives in this folder. Its backend and embedded bundle live
in `src/dante/pkg/dsx/workshop/`. Application startup mounts its independent HTTP
handler at `/dsx-workshop/` through `pkg/web_host`, sharing the existing listener and
authenticated proxies. Neither the report visualizer nor infrastructure UI
imports or embeds the course. No extra server or container is required.
From `orchestration/`, run `just assemble-blueprint dsx` to copy the browser
allowlist into the assembled Go package, or `just dante-build` to compile it.
`node --test blueprints/dsx/ui/workshop/tests/packaging.test.cjs` checks packaging boundaries.

`import-manifest.json` records the originating repository, commit and original
SHA-256 for every imported source file. `PROVENANCE.json` is included in the
served bundle. To reproduce the upstream snapshot into a new review directory:

```sh
python3 src/dsx/workshop/scripts/import-snapshot.py \
  --source /path/to/dsx-sim-lab-workshop --output /tmp/workshop-review
```

The source manifest is explicit: recordings, PDFs and development screenshots are excluded. Browser application imagery and its notices are retained. `bundle-manifest.json` independently lists the
served files; docs, labs, tests, authoring scripts and unpacked AI-skill sources
stay in the checkout. Downloadable AI skill ZIPs remain available.

Original workshop material is Apache-2.0, authorized by the repository owner
for this import. See LICENSE. API metadata, NVIDIA branding and other artwork
retain their distinct existing notices and licenses. Apache-2.0 does not
relicense third-party branding. Original copyright attribution is retained.

DANTE adaptations include deployment-supplied `config.js`, empty-by-default
AI workspace paths, source-relative authoring tools, sibling navigation and
text-labeled Codex and Claude launchers. Future
imports must review/reapply these adaptations; the extractor intentionally
cannot overwrite the integrated tree. Do not regenerate API snapshots during
packaging. Their commit, capture times, IDs and observed errors remain historic.

Set `global.dsx_workshop.enabled: true` and configure public defaults under
`global.dsx_workshop` as documented in
DANTE's Developer Workshop guide. All course API requests use the existing same-origin NICo proxy. The mode selector is removed, legacy simulation preferences are ignored, and the dormant simulator script is not loaded by the course. Day 2 read buttons also use this live transport.
The endpoint map covers all course operations and supporting configured routes.
The workshop calls NICo; RMS/DPF remain NICo backend dependencies.
Connection templates do not validate credentials or establish live readiness.
Choose a local checkout's `src/dsx/workshop` folder in AI launcher settings;
DANTE's container paths are not paths on the learner's desktop. Downloaded
skills require deliberate execution and current identity discovery.

The installation runbook uses the dedicated StratumSIM-only factory profile,
with VM lifecycle disabled and DPF required for every host. The previous verified deployment used non-DPF ingestion and does not qualify as DPF acceptance. Its site is selected with
`global.dsx_workshop.site_name`. Existing VM sites are not workshop
inventory. Downloaded skills were regenerated from these command templates.
An instructor-prepared workspace must not be overwritten.

Browser tests accept `CURRICULUM_URL` (including the `/dsx-workshop/` prefix) and
`PLAYWRIGHT_MODULE` (or an installed `playwright` package). Skill validation
uses an explicit `SKILL_VALIDATOR` path. Capture tools require an explicit live base URL and
output path, so packaging cannot accidentally refresh a historical snapshot.

Live course acceptance checks native host aggregate health and DPU agent health.
REST 956544eb serializes an empty host alert slice as explicit `null`; that is
accepted only with the `aggregate-host-health` source. Missing health and active
alerts fail. DPU reports must have an empty alert array and an observation within
five minutes. Run `node src/dsx/workshop/tests/native-health.test.cjs` for the
serializer compatibility and stale-report regression checks.

Allocation creation accepts exactly one constraint per request. The capacity
workbench offers Compute capacity and IP address space examples; submit and
verify both separately. The downloaded capacity skill includes
`references/allocation-ip.json` for its second request. The simulator rejects
combined constraints, matching the native API.

The Day 0/Day 1 course defaults to `ETHERNET_VIRTUALIZER`. Create a VPC,
wait for Ready, create its Subnet from the tenant IPv4 block, and attach the
instance with `subnetId`. FNN/VPC Prefix examples remain available as explicit
alternatives requiring backend support; the current workshop StratumSIM DPU
implementation supports Ethernet Virtualizer. The acceptance run covers the
41 guided operations, including Subnet creation/readback, and verifies native
instance, interface and DPU readiness before reporting completion.
Instance and machine inventory updates arrive independently. After the instance
is Ready, the acceptance check waits up to three minutes for its host to become
InUse while the other two hosts remain Ready. Every observation is retained;
this wait does not resubmit the instance request.

The workshop now requires `isDpfEnabled: true` for every Expected Machine.
The browser and downloaded request runner reject non-DPF host writes, including
an explicit false in an update. Old fixture exports are converted to DPF intent
when preparing a new host request; observed server responses are never rewritten.

DPF acceptance also requires native `dpf.enabled` and `dpf.used_for_ingestion`
on all three hosts. For each DPU the collector reads its current generation,
Ready condition, OperationalReady condition, and completed OSInstalled and
DPUClusterReady steps. Stock DPF retains the generations at which those two
steps completed. On the cluster host, run
`tests/collect-dpf-evidence.py --site-id <site UUID> --core-namespace <owned Core namespace>`
with one `--host-id` per host and one `--dpu-id` per DPU (three of each).
The collector checks namespace ownership and uses only Kubernetes reads and
a read-only SQL transaction against the dedicated workshop database. Save its
JSON output privately and set `WORKSHOP_DPF_EVIDENCE` to that file for
`tests/live-course.cjs --verify-terminal`. This command reads the existing
operation journal and checks the current site, rack, hosts, DPUs, instance and
interfaces. Observations expire after five minutes.


### Live-only browser verification

`tests/live-only.cjs` traverses all 17 lessons and all 20 Day 2 activities,
sends the ten Day 2 read requests through DANTE, checks that the simulator and
mode selector are absent even with a legacy simulation preference, and checks
that a failed network read remains an error. It only sends GET requests.
Provide `WORKSHOP_LIVE_READ_BINDINGS` as a JSON file containing the current
`org`, `siteId`, and `vpcId` (plus optional instance IDs); it contains no secrets.
Set `CURRICULUM_URL` to the deployed workshop URL and `PLAYWRIGHT_MODULE` to the
installed Playwright module. Set `WORKSHOP_LIVE_READ_REPORT` to save results.
This verifies the request transport, not tenant packet forwarding or enforcement.


### Upstream networking integration (2026-10-30)

Integrated the source changes from workshop [PR #1](https://github.com/ahunnargikar-nvidia/dsx-sim-lab-workshop/pull/1)
(head `cfc1ba0b430f3b4a2509081e20d23423c06c3d83`) and stacked
[PR #2](https://github.com/ahunnargikar-nvidia/dsx-sim-lab-workshop/pull/2)
(head `0a67fb3ad1860dc3288c2b60aeb982e67365dc90`) against their
original base `c1d6f9894bba60618d69d37fd3435e8e1d84ca55`. The original
snapshot manifest retains the pin for its curated subset; these are reviewed downstream adaptations,
not a replacement snapshot or a merge of the upstream PR branches.

The integration fixes stateless HTTP request/reply NSG examples, remote relay
return-route guidance and management VRF scoping. Day 2 distinguishes
desired DPU configuration from agent/applied state, explains startup-only
network-segment seeding and keeps newer profile mutations release-gated.

The three-host exercise uses Hosts 1 and 2 in VPC A and Host 3 in VPC B under
one tenant, with a healthy HTTP baseline, a scoped NSG block/restore and a
separate VPC isolation test. It defaults to the existing Ethernet Virtualizer
Subnet/instance flow; FNN prefixes and /31 interface pairs remain explicit
supported-deployment alternatives. Compute and IP allocations remain separate,
with one constraint each. Packet tests require executable guests and actual
forwarding; the browser does not execute them or establish enforcement.

The 17-step structure, overview graphics, live-only transport, and DPF intent checks are retained. Rendered guides are allowlisted
under `assets/guides/`; lab sources remain outside the HTTP bundle. AI-skill archives are rebuilt from the integrated source rather than
copied from upstream. No deployment or live traffic validation is implied.


### Customer network boundary (2026-10-30)

Day 2 teaches topology and the DSX-facing interconnect agreement without an
external appliance or router deployment. `day2-networking.js` exposes the main
configuration as `DAY2_NETWORK`. Diagrams show the existing rack, the agreed
interconnect and a customer-provided network black box. Read-only DSX inspection,
release gates and the optional three-host east-west exercise remain available.
External HTTP tests can use an approved customer endpoint.

The three-host exercise source lives under `labs/networking/`. Generate its
source HTML and browser guide with `node scripts/build-network-guides.cjs`
(provide `MARKED_MODULE` if marked is not installed locally), then regenerate
AI skills and the embedded bundle. Downloaded skills include only the authored
networking guide and optional manual Linux references, not external appliances.
The import manifest keeps the original pin and hashes for the retained upstream
subset; removed runtime/tooling entries are excluded. New renamed downstream
files are maintained in DANTE rather than imported under nonexistent upstream
paths. No live device or deployment changes are made by the course.
