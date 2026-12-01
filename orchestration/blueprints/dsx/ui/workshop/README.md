# GTC DSX Developer Workshop

This is the curated DANTE import. All course API requests, including Day 2,
use the live NICo service through DANTE's same-origin proxy. There is no request
mode selector. Stored simulation preferences are ignored. The simulator source
is retained for isolated tests and future use, but is not loaded by the course.
The Mirage workshop uses Incus on the ARM64 host for its workers and fabric router.
For a new Mirage lab, follow the [Mirage workspace guide](../../examples/full-deploy-inputs/mirage.md).
On an instructor-prepared lab, open `/dsx-workshop/` on the Visualizer and start
with site and hardware inventory.

See [INTEGRATION.md](INTEGRATION.md) for embedding and provenance. Historical
deployment notes below describe dated snapshots, not the current lab.

A working HTML curriculum prototype for platform engineers to practice building an integration between their Platform and DSX Services. Open [the curriculum](index.html) directly, or serve this directory:

```sh
git clone https://github.com/ahunnargikar-nvidia/dsx-sim-lab-workshop.git
cd dsx-sim-lab-workshop
python3 -m http.server 8765 --bind 127.0.0.1
```

The standalone server previews the layout only; live requests require DANTE's
configured same-origin proxy. Open `/dsx-workshop/` on the running DANTE Visualizer
for exercises. Missing connections and failed requests are shown as errors;
no simulated responses are substituted. Progress uses browser localStorage.
Historical captured GET observations remain separately labeled.

Read [DEPLOYMENT_ALIGNMENT.md](DEPLOYMENT_ALIGNMENT.md) for the current deployment assessment, exact source pin, observed gaps and preparation sequence. Open [the deployed CRUD reference](http://127.0.0.1:8765/#setup?view=api) to inspect calls.

## What is implemented

- A unified step workspace keeps the diagram on the left and a single inspector on the right. A single Learn & run panel shows the selected component explanation immediately above its API workbench; installation uses Learn & build for the command runbook. There are no Learn/API tabs to switch. Selecting a component updates its explanation and matching request together. Longer component details, step guides, definitions, bindings and historical results expand on demand. Lesson panels, code blocks and request editors expand with their content and use the page scroll; on small screens the inspector follows the diagram. Use **Full screen** in the inspector header to expand the API workbench. Requests and responses appear side by side on desktop, with one scroll area for the full-screen workbench. **Exit full screen** or **Esc** restores the diagram without losing inputs, selected operations or results. Small screens stack the request and response.
- A shared type scale uses 17px base text, 16px descriptions and controls, 14px code, 12px diagram labels, and larger component headings. The responsive layout wraps controls and navigation as needed.
- Diagram arrows use clear space around boxes, fixed-size arrowheads, wider row and column gaps, and separate routing lanes and connection points. Resource relationships remain fixed while a component is selected.
- An opening Install the Simulation Lab step provides five illustrated, clickable build/launch cards, an expanded workflow view, configurable command templates, clipboard copying and a persisted installation checklist. The hardware illustrations come from the main README diagram, which learners can open in full from the expanded workflow; all labels, numbering, selection and DSX Services wording are native to the page. It uses the combined ARM64 source-stack profile; commands run in the learner’s terminal.
- Seventeen steps with component guides, diagrams, installation commands, guided API requests, objectives and deliverables, including five Day 2 topology and routing workflows.
- A **Download AI skill** button on every step provides a self-contained ZIP with a `SKILL.md`, that step's workflow, completion checks, and either installation commands or its pinned API workbench and a Python request helper. Bundles contain placeholders rather than captured lab identities or browser-entered settings. Downloads leave learner progress unchanged.
- **Open in Codex** and **Open in Claude** buttons on every step prepare a new desktop session with the matching local skill, objective and selected network model. Claude opens its Code workspace inside Claude Desktop. Both leave the prompt ready to send; the browser does not start execution. The adjacent settings button lets each learner save the absolute local curriculum-folder path and copy the prompt as a fallback.
- Choose **Codex** or **Claude** to open the current step in the desktop app. The adjacent download button saves the step’s AI skill.
- Every Cloud Resources view uses a tree, including the cloud layers opened from the infrastructure, host, DPU and switch steps. Scope, capacity and network reuse the same trees wherever those stages appear. Platform mapping separates the platform and provider branches with a dashed request-to-tenant mapping. Capacity branches connect instance-type eligibility, allocations and tenant/IP capacity. OS/access branches converge on the instance through separate boot, bootstrap and SSH routes. DPU attachment follows the network into the interface, physical/virtual function, DPU and data ports, with the instance/host context on its own branch. The capstone groups infrastructure into seven components and uses two-way links for database read/write and DSX API requests/results. Network trees separate the attachment path, policy branches and address/DNS dependencies; Flat resolves HostInband attachments with autoNetwork: true on eligible zero-DPU/NIC-mode hosts. Its attachment tree shows a host data NIC without a managed-DPU branch. Arrow routes have dedicated space, stay clear of boxes and other arrows, and remain fixed when selection changes. Select a numbered box directly by click or keyboard to update its description and matching request; there is no separate resource dropdown. The network-model control remains available for FNN, Ethernet Virtualizer and Flat.
- Collapsible component diagrams in every step, selectable subcomponents, related DSX Services requests, and deep links that preserve the host and port selected in the overview rack. Callout numbers restart at 1 in each step’s diagram and match its controls and descriptions; they are not identifiers shared between steps.
- A host onboarding explorer with six clickable ingestion stages, a simplified host view, exact request links, status-history navigation and a host-preserving handoff to the separate BlueField step. Host explanations distinguish infrastructure control, RMS hardware operations and DPF provisioning.
- Hardware workflows use open numbered timelines above their component illustrations. NVLink switches and power shelves separate Expected declarations, discovery, identity matching and observed state. BlueField follows host association, discovery, provisioning, interfaces and health without inventing an Expected DPU endpoint. Rack validation retains its five read-only guided requests above a labeled reference rack. Timeline stages and hardware both select their descriptions and matching requests; DPU links retain the selected host.
- The four Day 1 preparation steps use clickable timelines above their resource trees: provider/tenant mapping and inventory, compute/IP capacity, tenant networking, and OS/SSH preparation. Each action explains its inputs and outcome, highlights related resources, and selects the matching API request without submitting it or completing progress. Network actions switch between VPC Prefix and Subnet requests for FNN and Ethernet Virtualizer; Flat omits both explicit network-resource actions. Numbering restarts at 1 in each step, with resource callouts following the actions. Tree relationships remain fixed while the selected action changes.
- Clickable three-host DSX Simulation Lab rack with host/DPU BMCs, Out Of Band (OOB) management and data-port step links, a keyboard-accessible BlueField interface detail dialog, and light/dark themes.
- API requests: all 118 operations across 24 resources have editable, populated request examples and simulated HTTP responses. Create, update and delete change a shared browser lab; later reads use its resource IDs and state. Status codes, JSON bodies, response headers and elapsed time accompany each result. Curl and historical GET snapshots remain expandable.
- Guided API sequences use the same simulated lab and return API-shaped JSON, with sequential exercise gates, request checks, and optional wrong-role and timeout scenarios.
- Network-aware capstone resource plan: FNN → VPC Prefix / `vpcPrefixId`; ETHERNET_VIRTUALIZER → IPv4 Subnet / `subnetId`; FLAT → autoNetwork: true, neither explicit network object nor interfaces/secondaryVpcIds, and an eligible zero-DPU/NIC-mode host with operator-prepared HostInband segments. This is an alternative outside the three managed-DPU baseline.
- Backend-aware Platform gate: StratumSIM-only cannot establish executable guest/application success.
- Deployment alignment matrix for compute, DPUs, switches, power, racks, storage and facilities.
- Locally persisted progress from installation command checks and guided API requests.
- Source ledger distinguishing retrieved sources from unread references.

The request paths, fields and HTTP codes come from the pinned contract.
**Send live request** calls the deployed API. Responses remain empty until a
request is sent. **Reset example** restores request inputs only. The dormant
`simulation-api.js` remains available for isolated simulator tests.

The dormant simulator test seed contains one site and rack, three ARM64 hosts, three host-associated BlueField DPUs and six host/DPU BMC endpoints. Reference NVLink-switch and power-shelf components support those steps; their presence in this browser scenario does not establish support in a running backend. Tenant capacity, provider/derived IP Blocks, FNN/Ethernet Virtualizer/Flat VPCs, networks, OS/access records and a sample instance provide connected examples. Creating Expected records changes intended inventory and never fabricates a fourth discovered host. Rack validation reports declarations missing from that physical inventory.

The dormant test mock models Pending → Ready on subsequent GET, instance host assignment/release, model-specific interface attachment, non-overlapping tenant prefixes, rack power tasks and basic request errors. It is a simulated adapter, not a complete implementation of DSX authorization, reconciliation or scheduling. No guest boots, SSH connections or application execution are claimed. Historical GET snapshots retain their original timestamp/status and are separate from simulated responses. No bearer tokens or BMC passwords are requested. Downloadable AI skills retain real API templates and their explicit execution controls; they do not execute the browser adapter.

## Course sequence

Day 0 — Discovery, Validation & Ingestion — covers steps 1–7: install DSX Simulation Lab, inspect the site, ingest hardware and validate its inventory. For an instructor-prepared lab, review the installation evidence and proceed to the component operations. Day 1 — Isolation, Lockdown & Provisioning — covers steps 8–12: map your platform to DSX Services, define tenant capacity, create networks, prepare OS/access and provision instances through the platform integration capstone. These groups follow [NVIDIA’s lifecycle terminology](https://docs.nvidia.com/infra-controller/documentation/overview/day-0-day-1-day-2-lifecycle). Day 2 — Operate & Extend Network Topologies — covers steps 13–17: routed management, service routes, the admin overlay, tenant service/external access, and routing changes with rollback. Step IDs, API sequences and saved progress remain stable.

| Step | Focus |
|---|---|
| Install the Simulation Lab | Get the source, build DSX Simulation Lab, generate the workspace, run the deployment and verify readiness |
| Inspect Sites & Hardware Inventory | Orient to the site, services, rack and host/DPU pairs |
| Ingest Compute Hosts | Declare the host, discover its BMC, inspect hardware, track ingestion, validate and confirm Ready |
| Inspect BlueField DPUs & Network Interfaces | Inspect host/DPU relationships and interfaces |
| Ingest NVLink Switches | Distinguish Ethernet and GPU fabrics |
| Ingest Power Shelves & Control Rack Power | Inspect shelf identity and power operations |
| Validate Infrastructure Inventory | Read site/rack validation differences and rack task results, then record a readiness decision |
| Map Your Platform to DSX Services | Map a service request to tenant, compute, network, OS and readiness |
| Define Instance Types & Allocate Tenant Capacity | Map tenant accounts, instance types, eligible hosts, compute/IP allocations |
| Create Tenant VPCs & Networks | Declare a VPC, matching prefix/subnet, routing and security; plan interface/address assignment |
| Register OS Definitions & SSH Key Groups | Declare Templated iPXE boot, ARM64 artifacts, bootstrap data and SSH key groups |
| Provision Tenant Instances & Integrate Your Platform | Compose an instance, inspect assigned IP/MAC addresses, then verify runtime, storage, DNS and service readiness |

**Validate Infrastructure Inventory** introduces five read-only guided calls that do not appear in the earlier component sequences: `get-all-rack`, `validate-racks`, `get-rack`, `validate-rack` and `get-rack-tasks`. It focuses on validation differences, coverage and task results. Rack-specific reads use a discovered rack ID; site-wide validation remains available when discovery returns no registered racks. Component timelines can also open rack detail and validation in the contract workbench; this step owns the consolidated five-call guided review. Expected Rack creation stays in the general CRUD reference. Earlier progress for unchanged calls is retained; the revised validation step requires its new calls.

## Simulation method

Each component begins with its role in a tenant cloud and the desired identity/topology. Learners inspect the relevant API request, edit its inputs and follow the request dependencies. Optional authorization and timeout scenarios remain in the guided workbench. Installation completion records the five command-stage checks; actual readiness is established by the terminal report and live probes. API-step completion requires every guided request, with no separate quiz or verification section. Learners can explore steps freely; the browser gates only the request order within each step.

Ethernet Virtualizer is the course default: create a Subnet and attach the instance using `subnetId`. In the cloud explorer, select FNN or Flat explicitly to explore an alternative that requires backend support. FNN shows a VPC Prefix; Ethernet Virtualizer shows a Subnet; Flat skips explicit prefix/subnet creation and requires autoNetwork: true on eligible zero-DPU/NIC-mode hosts with prepared HostInband segments. The operator supplies underlay routing/firewall isolation; an NSG association is not DPU enforcement. The browser baseline rejects Flat instance creation because all three hosts use managed DPUs. Its FNN/Ethernet Virtualizer Ready responses model API workflows and do not certify native simulator network support. The corresponding workbench examples follow that choice. Your Platform, its Platform Database, bootstrap/runtime work and external DNS/storage services are labeled by ownership; their context links do not invent DSX Services CRUD endpoints. Advanced InfiniBand/NVLink partitions, VPC peering and DPU services stay in expandable step topics.

Existing progress is migrated by operation identity when network/capstone steps change. The new capacity and boot/access steps have their own completion records.

Do not grade a live lab by the browser completion percentage. Grade separately:

1. Intended and discovered identities/relationships agree, including backend/dataset omissions.
2. API authorization and tenant/provider scope are correct.
3. Resource readiness and terminal task results are observed within deadlines.
4. On an executable backend, guest connectivity and application HTTP behavior pass.
5. A second tenant is isolated using supported enforcement and actual traffic probes.
6. Owned resources are deleted in reverse dependency order without removing shared infrastructure.

## Public-source accuracy review

Read [PUBLIC_ACCURACY_AUDIT.md](PUBLIC_ACCURACY_AUDIT.md) for the October 24, 2026 audit of all twelve steps, diagrams, API examples and AI skill bundles against public NVIDIA DSX, Infra Controller and RMS material. The machine-readable evidence is [assets/public-source-audit.json](assets/public-source-audit.json). The fresh-clone follow-up, [INTERFACE_SOURCE_AUDIT.md](INTERFACE_SOURCE_AUDIT.md), checks implementation behavior and NICo/RMS protobuf version alignment. All 118 stored operation definitions exactly match the public specification at the course pin. Current public main has version differences, so the workbench remains tied to the captured lab revision. Hardware, network ranges and ARM64 capacity examples remain explicitly lab/profile-specific.

## Source provenance

Read [ANALYSIS.md](ANALYSIS.md) for the starter-pack assessment, source usage and next implementation steps. The HTML Sources view contains the reference links and access boundaries.

The current API metadata records the infra-controller revision and specification digest in `assets/contract.js`. See [NOTICE](NOTICE) for the source revision. The current workspace is `/private/tmp/nico-cold-stack-spark2-20261016`. The initial design also inspected DSX Simulation Lab documentation at `9f18dbd17bdb101f41d9810e6dbf98b471c24135`; that earlier documentation is separate from current deployment evidence. The installation step reads the current local DSX Simulation Lab README, combined source-stack guide and generator at checkout HEAD `afc1bf077c1d25de0efd3f966b2a7bce340282de`, including its working-tree content. Source access, exact workshop revisions and a supported dataset are supplied by the instructor. Original source checkouts were not modified.

Refresh the API metadata deliberately after selecting the workshop source version:

```sh
python3 -m venv /tmp/dsx-curriculum-tools
/tmp/dsx-curriculum-tools/bin/pip install pyyaml jsonschema
/tmp/dsx-curriculum-tools/bin/python scripts/extract_contract.py \
  --source /path/to/infra-controller \
  --spec /path/to/verified-deployed-spec.yaml \
  --commit 956544eb66ab86b60df9452d9ec649a711f82304
# Requires the local DSX Simulation Lab proxy; performs GET requests only:
/tmp/dsx-curriculum-tools/bin/python scripts/capture_deployment.py \
  --base http://127.0.0.1:8888/proxy/nico-rest \
  --org test-org --output /tmp/reviewed-deployment-snapshot.js
```

Verify the deployed source revision and digest before refreshing. Review deployment-specific notes when the inventory changes. The extractor uses YAML 1.2 boolean handling to preserve power enum strings such as `on`, `off` and `On`.

## Validation

Regenerate the downloadable skills after changing curriculum content, installation commands or API examples:

```sh
node scripts/build-ai-skills.cjs
```

To use a download, extract its skill folder and give the AI agent its `SKILL.md` with a request to execute that step on the selected lab. The installation skill contains the five build/deploy command stages. API skills include `references/config.example.json`, exact operation/schema metadata and `scripts/request.py`. The helper lists or previews requests by default; `--execute` sends one request and `--output` records its actual HTTP result. Bind current gateway/organization/resource IDs and supply authentication privately through `DSX_API_TOKEN` when required. The browser does not execute these requests or install skills into an agent automatically. Network examples cover FNN, Ethernet Virtualizer and Flat; capability gates and ownership checks remain part of each skill's workflow.

The desktop buttons use the supported [Codex new-chat links](https://learn.chatgpt.com/docs/reference/commands#deep-links) and [Claude Desktop Code links](https://support.claude.com/en/articles/14729294-open-claude-desktop-with-a-link). The generated manifest defaults to the folder where the skills were built. After moving/copying the course to another computer, rebuild the skills or change **AI agent workspace settings** to its local course directory. The desktop app must be installed; Claude confirms the linked folder. A regular Claude chat is not used for local shell execution. No custom URL handler, global skill installation, API token or browser-to-shell service is required. The buttons reference the existing skill folders, so downloading/extracting the ZIP is optional when the full course workspace is present.

```sh
node --check app.js
node --check curriculum.js
node --check crud-workbench.js
node --check simulation-api.js
node tests/simulated-api.cjs
/tmp/dsx-curriculum-tools/bin/python tests/simulated-api-schema.py
node --check cloud-diagram.js
node tests/validate-contract.cjs
/tmp/dsx-curriculum-tools/bin/python tests/validate-schema.py
node tests/crud-contract.cjs
/tmp/dsx-curriculum-tools/bin/python tests/validate-schema.py /tmp/dsx-crud-samples.json
# With the local HTTP server running and Playwright + Chromium installed:
node tests/browser.cjs
node tests/hardware-explorer.cjs
node tests/lesson-diagrams.cjs
node tests/host-onboarding.cjs
node tests/component-workflows.cjs
node tests/day1-workflows.cjs
node tests/component-correlation.cjs
node tests/combined-inspector.cjs
node tests/fullscreen-workbench.cjs
node tests/install-lab.cjs
node tests/crud-workbench.cjs
node tests/simulated-workbench.cjs
node tests/cloud-diagram.cjs
node tests/ai-skills.cjs
node tests/agent-launch.cjs
node tests/infrastructure-validation.cjs
# Python environment with PyYAML and jsonschema; helper execution uses only a local mock server:
python3 tests/ai-skills.py
```

Installation checks cover the new Day 0 entry point, Day 1 platform mapping, command quoting/syntax, configuration and copying, manual completion, retained earlier progress, collapse and responsive layouts. They do not execute the generated shell commands.

The browser tests use the bundled Playwright path on this workstation; set `PLAYWRIGHT_MODULE` elsewhere. They cover every step and all 118 reference operations, request rejection, injected faults, capstone models, persistence, diagrams, CRUD copying/bindings, observed errors, themes and mobile overflow. Combined-inspector checks cover all twelve desktop layouts, simultaneous explanation/workbench visibility, fixed diagram geometry, component-to-request updates, host/model context, keyboard component selection, guided drafts, collapsed references, navigation and mobile stacking. Full-screen checks cover all eleven API steps, full-screen scrolling, CRUD/guided execution, unchanged drafts/results/parameters, keyboard and focus restoration, route cleanup, and light/dark desktop/mobile layouts. Cloud checks cover owner boundaries, model-specific API links, hardware context, keyboard focus and progress migration. JSON Schema checks cover 14 guided bodies and 43 CRUD bodies with typed placeholders bound. Simulation tests exercise all 118 operations, preview isolation, CRUD readback, the three-host identity graph, lifecycle transitions, network models and the complete guided sequence; JSON Schema checks validate request and response bodies. Browser interception verifies that no fetch/XHR or lab API request is sent. These checks establish simulated behavior and payload shape, not live server acceptance, available capacity, artifact bootability or application readiness.

## Connected lab phase

The target and source contract are now selected and read-only observations captured. Before the live capstone, prepare instance types/associations, compute and IP allocations, a bootable ARM64 OS and SSH access. Then validate actual instance boot, guest connectivity and application readiness. An executing adapter should keep credentials outside browser storage, track resource ownership, reconcile ambiguous creates and bound polling.

The course sends live requests through the same-origin NICo proxy. The three-host workshop requires
`isDpfEnabled: true`; requests that disable DPF are rejected. DPF provisioning
must also be enabled at the site and must actually complete. See
[the native acceptance checks](INTEGRATION.md) for the evidence required.
The earlier Ethernet live run used non-DPF ingestion and does not qualify under
this requirement. The StratumSIM DPF bootstrap/runtime integration is pending;
do not treat the existing deployment as a verified DPF lab. The workshop uses
StratumSIM and keeps vmctl/VM lifecycle disabled. Storage APIs/CSI and cooling/UPS
behavior remain extension contracts.

## Lesson network annotations

Hardware steps label the vmctl + DPF address defaults from DANTE main `4e48d322018c7d59f8a0aebbdb6b225b7bac5dd5`. `lab-networking.js` holds the shared ranges, per-host boot/admin reservations and pinned source links. The overview omits address annotations.

- BMC and DPU OS management: `192.168.50.0/24`, with distinct DHCP leases; no fixed per-controller addresses are invented.
- Host boot/admin PF: `192.168.49.5/24`, `.6/24`, `.7/24` for Hosts 1–3, from the three-host renderer’s reservations.
- ToR loopback/VTEP: `10.120.0.1/32`. Service transit defaults to `10.125.0.0/30`: ToR `10.125.0.1`, existing control-plane host `10.125.0.2`.
- DPU fabric loopback allocator: `10.120.0.240`–`10.120.0.249`. Port0/Port1 do not receive a fixed DPU-OS IPv4 address; HBN owns service L3 and the fabric uses IPv6 link-local peering. These addresses do not define the tenant network.

Select a labeled port to see its network role beside the API workbench. The source disclosure distinguishes configuration defaults, actual runtime discovery and the browser’s simulated payloads. StratumSIM datasets and generated-workspace overrides can differ. These labels do not change the browser simulation, provision VMs, query DHCP, or assign an address to reference NVLink/power components.

Selecting a port now also displays a short **IP address assignment** explanation directly in the right-hand inspector, above the workbench. It distinguishes DHCP leases, reservations, configured ToR addresses, fabric loopback allocation, and tenant IP allocation. Full network values and source details remain expandable.

Hardware illustrations use native SVG champagne-gold chassis, brushed grain, metallic highlights, dark rack rails and connector wells, with green PCB interiors. The visual finish follows the tray/rack presentation in [NVIDIA’s DGX GB hardware reference](https://docs.nvidia.com/dgx/dgxgb200-user-guide/hardware.html); the simplified three-host lab remains the course topology. Material styling applies to physical equipment rather than cloud objects and software components, and stays readable in both themes.

The BlueField lesson and enlarged hardware dialog use a photo-inspired native SVG card with a black PCB, silver port cages, chip packages, passive components, mounting holes and a notched gold PCIe edge. Existing SoC/BMC/port/PCIe callouts, host context, numbering and API bindings are retained. Internal callout positions remain schematic; the reference photo is not used to identify a particular BMC chip or confirm a card SKU. The compact overview rack keeps its simpler card symbols.

## Day 2: the rack interconnect and customer-provided network

Five steps explain management discovery, shared services, host provisioning,
tenant traffic and controlled routing-policy changes. The existing three-host
rack, DSX agents and fabric remain the starting point. The customer network is
shown as a black box: agree on prefixes, VLAN/VRF context, next hops or BGP peers,
service VIPs, MTU, permitted protocols and return routes, then match the relevant
DSX configuration. No external network emulator or Linux gateway setup is a
prerequisite. The main workflow offers topology notes and explicit DSX API reads.

The [three-host networking guide](labs/networking/east-west.md) maps two hosts into VPC A
and the third into VPC B under the same tenant. Explain its expected paths first;
HTTP, NSG block/restore and VPC-isolation tests are optional and require running
guests with supported forwarding. API reads alone are not packet evidence.

A collapsed optional section retains the manual Linux references for separately
requested routing experiments. The main course focuses on the DSX interconnect
agreement. Skill downloads contain that guidance and the three-host exercise;
newer profile-mutation APIs stay gated.

Recordings, PDFs and historical audits retain their dated snapshots. These
course edits do not configure the Spark network or perform rack operations.

## Beginner's training guide

Read the [updated PDF](docs/beginners-guide/output/pdf/dsx-simulation-lab-beginners-guide-20261024.pdf) or its [searchable HTML companion](docs/beginners-guide/output/tutorial/dsx-simulation-lab-beginners-guide.html). The new Day 2 section starts on page 51; it covers all five topology workflows, definitions, diagrams, IP assignment, backend choices and version-gated APIs. Editable source, the original report and request examples are kept together under [docs/beginners-guide](docs/beginners-guide/README.md).
