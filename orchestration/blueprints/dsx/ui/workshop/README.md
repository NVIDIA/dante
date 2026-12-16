# Interactive AI Factory Simulation

Devlab is a blueprint that developers can use to set up an InfraSim simulation
environment using containers.

This is the curated DSX import. All course API requests
use the live NICo service through DSX's same-origin proxy. There is no request
mode selector. Stored simulation preferences are ignored. The simulator source
is retained for isolated tests and future use, but is not loaded by the course.
The workshop runs its workers and fabric router in containers on the ARM64 host.
For a new lab, follow the [workspace guide](../../examples/full-deploy-inputs/devlab.md).
On an instructor-prepared lab, open `/dsx-workshop/` on the Visualizer and start
with site and hardware inventory.

Open the bundled course from **Links → DSX Workshop** in the deployment Visualizer. Requests use the paired site's same-origin proxy. The page displays the live response and any connection errors.

For a local layout preview, run this command from the DANTE checkout and open `http://127.0.0.1:8765/`.

```sh
python3 -m http.server 8765 --bind 127.0.0.1 --directory orchestration/blueprints/dsx/ui/workshop
```

The [deployment alignment guide](DEPLOYMENT_ALIGNMENT.md) maps the NVL72 equipment to NICo and workshop checks. [Integration and provenance](INTEGRATION.md) describes the embedded course.

## What is implemented

- Select a component in the diagram to see its role in onboarding. Each lesson presents its guided requests or installation commands in order. **Full screen** expands the activity. **Exit full screen** or **Esc** restores the diagram and preserves the current inputs and response.
- A shared type scale uses 17px base text, 16px descriptions and controls, 14px code, 12px diagram labels, and larger component headings. The responsive layout wraps controls and navigation as needed.
- Diagram arrows use clear space around boxes, fixed-size arrowheads, wider row and column gaps, and separate routing lanes and connection points. Resource relationships remain fixed while a component is selected.
- Operators bring up the lab from the laptop checkout using the [setup skill](../../skills/setup-dsx-lab/SKILL.md). Learners start by opening the live rack and inspecting a running instance.
- Ten steps with component guides, diagrams, installation commands, guided API requests, objectives and deliverables.
- A **Download AI skill** button on every step provides a self-contained ZIP with a `SKILL.md`, that step's workflow, completion checks, and either installation commands or its pinned API workbench and a Python request helper. Bundles contain placeholders rather than captured lab identities or browser-entered settings. Downloads leave learner progress unchanged.
- **Open in Codex** and **Open in Claude** buttons on every step prepare a new desktop session with the matching local skill, objective and selected network model. Claude opens its Code workspace inside Claude Desktop. Both leave the prompt ready to send; the browser does not start execution. The adjacent settings button lets each learner save the absolute local curriculum-folder path and copy the prompt as a fallback.
- Choose **Codex** or **Claude** to open the current step in the desktop app. The adjacent download button saves the step’s AI skill.
- Every Cloud Resources view uses a tree, including the cloud layers opened from the infrastructure, host, DPU and switch steps. Scope, capacity and network reuse the same trees wherever those stages appear. Platform mapping separates the platform and provider branches with a dashed request-to-tenant mapping. Capacity branches connect instance-type eligibility, allocations and tenant/IP capacity. OS/access branches converge on the instance through separate boot, bootstrap and SSH routes. DPU attachment follows the network into the interface, physical/virtual function, DPU and data ports, with the instance/host context on its own branch. The capstone groups infrastructure into seven components and uses two-way links for database read/write and DSX API requests/results. Network trees separate the attachment path, policy branches and address/DNS dependencies; Flat resolves HostInband attachments with autoNetwork: true on eligible zero-DPU/NIC-mode hosts. Its attachment tree shows a host data NIC without a managed-DPU branch. Arrow routes have dedicated space, stay clear of boxes and other arrows, and remain fixed when selection changes. Select a numbered box directly by click or keyboard to update its description and matching request; there is no separate resource dropdown. The network-model control remains available for FNN, Ethernet Virtualizer and Flat.
- Collapsible component diagrams in every step, selectable subcomponents, related DSX Services requests, and deep links that preserve the host and port selected in the overview rack. Callout numbers restart at 1 in each step’s diagram and match its controls and descriptions; they are not identifiers shared between steps.
- A host onboarding explorer with six clickable ingestion stages, a simplified host view, exact request links, status-history navigation and a host-preserving handoff to the separate BlueField step. Host explanations distinguish infrastructure control, RMS hardware operations and DPF provisioning.
- Hardware workflows use open numbered timelines above their component illustrations. NVLink switches and power shelves separate Expected declarations, discovery, identity matching and observed state. BlueField follows host association, discovery, provisioning, interfaces and health without inventing an Expected DPU endpoint. Rack validation retains its five read-only guided requests above a labeled reference rack. Timeline stages and hardware both select their descriptions and matching requests; DPU links retain the selected host.
- The four Day 1 preparation steps use clickable timelines above their resource trees: provider/tenant mapping and inventory, compute/IP capacity, tenant networking, and OS/SSH preparation. Each action explains its inputs and outcome, highlights related resources, and selects the matching API request without submitting it or completing progress. Network actions switch between VPC Prefix and Subnet requests for FNN and Ethernet Virtualizer; Flat omits both explicit network-resource actions. Numbering restarts at 1 in each step, with resource callouts following the actions. Tree relationships remain fixed while the selected action changes.
- Clickable NVL72 DSX Simulation Lab rack with host/DPU BMCs, Out Of Band (OOB) management and data-port step links, a keyboard-accessible BlueField interface detail dialog, and light/dark themes.
- **Explore OpenAPI** in the workshop header opens the configured API explorer. Standalone previews link to the pinned public specification.
- Numbered workflow stages select the matching live request in both the diagram and the request panel. In host onboarding, read or create the expected host, find its BMC, inspect its machine inventory, follow its status history and read its health report. **Next** runs the next read. **Watch every 5 s** refreshes ingestion history until stopped or until the learner leaves the stage. Writes require **Send live request**.
- Guided requests use the live workshop proxy. Edit inputs, send the request and inspect its response before proceeding to the dependent operation.
- Network-aware capstone resource plan: FNN → VPC Prefix / `vpcPrefixId`; ETHERNET_VIRTUALIZER → IPv4 Subnet / `subnetId`; FLAT → autoNetwork: true, neither explicit network object nor interfaces/secondaryVpcIds, and an eligible zero-DPU/NIC-mode host with operator-prepared HostInband segments. This is an alternative outside the NVL72 rack.
- Backend-aware Platform gate: verify guest boot and application health on a backend that runs the guest.
- Deployment alignment matrix for compute, DPUs, switches, power, racks, storage and facilities.
- Locally persisted progress from installation command checks and guided API requests.
- Source ledger distinguishing retrieved sources from unread references.

The request paths, fields and HTTP codes come from the pinned contract.
**Send live request** calls the deployed API. Responses remain empty until a
request is sent. The dormant
`simulation-api.js` remains available for isolated simulator tests.

The offline simulator reads a projection of the NVL72 equipment. After editing the bundled equipment YAML, run `python3 scripts/build-rack-inventory.py` from this directory to refresh the projection. Its 18 hosts expose 36 attached BlueFields. The rack has six Ethernet switches, nine NVLink switch trays and eight power shelves. Tenant capacity, provider/derived IP Blocks, FNN/Ethernet Virtualizer/Flat VPCs, networks, OS/access records and a sample instance provide connected examples. Creating Expected records updates the intended inventory. Discovery reads return the authored equipment. Rack validation reports declarations missing from that physical inventory.

The dormant test mock models Pending → Ready on subsequent GET, instance host assignment/release, model-specific interface attachment, non-overlapping tenant prefixes, rack power tasks and basic request errors. It is a simulated adapter, not a complete implementation of DSX authorization, reconciliation or scheduling. No guest boots, SSH connections or application execution are claimed. No bearer tokens or BMC passwords are requested. Downloadable AI skills retain real API templates and their explicit execution controls; they do not execute the browser adapter.

## Course sequence

Day 0 — Discovery, Validation & Ingestion — covers steps 1–6: access the rack instances, inspect the site, ingest hardware and validate its inventory. Day 1 — Isolation, Lockdown & Provisioning — covers steps 7–10: map your platform to DSX Services, define tenant capacity, create networks, prepare OS/access and provision instances through the platform integration capstone. These groups follow [NVIDIA’s lifecycle terminology](https://docs.nvidia.com/infra-controller/documentation/overview/day-0-day-1-day-2-lifecycle). The old site and platform lesson links open the corresponding host and capacity checks.

| Step | Focus |
|---|---|
| Access AI Factory Lab Instances | Select a chassis, inspect its live container interfaces and open running roles in separate terminal tabs |
| Ingest Compute Hosts | Submit the selected equipment profile’s host declarations together, follow one host through readiness, and optionally delete the declarations to repeat host declaration |
| Inspect BlueField DPUs & Network Interfaces | Inspect host/DPU relationships and interfaces |
| Ingest NVLink Switches | Distinguish Ethernet and GPU fabrics |
| Ingest Power Shelves & Control Rack Power | Inspect shelf identity and power operations |
| Validate Infrastructure Inventory | Read site/rack validation differences and rack task results, then record a readiness decision |
| Define Instance Types & Allocate Tenant Capacity | Map tenant accounts, instance types, eligible hosts, compute/IP allocations |
| Create Tenant VPCs & Networks | Declare a VPC, matching prefix/subnet, routing and security; plan interface/address assignment |
| Register OS Definitions & SSH Key Groups | Declare Templated iPXE boot, ARM64 artifacts, bootstrap data and SSH key groups |
| Provision Tenant Instances & Integrate Your Platform | Compose an instance, inspect assigned IP/MAC addresses, then verify runtime, storage, DNS and service readiness |

**Validate Infrastructure Inventory** introduces five read-only guided calls that do not appear in the earlier component sequences: `get-all-rack`, `validate-racks`, `get-rack`, `validate-rack` and `get-rack-tasks`. It focuses on validation differences, coverage and task results. Rack-specific reads use a discovered rack ID; site-wide validation remains available when discovery returns no registered racks. Explore OpenAPI for Expected Rack creation and other operations. Earlier progress for unchanged calls is retained; the revised validation step requires its new calls.

## Simulation method

Each component begins with its role in a tenant cloud and the desired identity/topology. Learners inspect the relevant API request, edit its inputs and follow the request dependencies. Installation completion records the five command-stage checks; actual readiness is established by the terminal report and live probes. API-step completion requires every guided request, with no separate quiz or verification section. Learners can explore steps freely; the browser gates only the request order within each step.

Ethernet Virtualizer is the course default: create a Subnet and attach the instance using `subnetId`. In the cloud explorer, select FNN or Flat explicitly to explore an alternative that requires backend support. FNN shows a VPC Prefix; Ethernet Virtualizer shows a Subnet; Flat skips explicit prefix/subnet creation and requires autoNetwork: true on eligible zero-DPU/NIC-mode hosts with prepared HostInband segments. The operator supplies underlay routing/firewall isolation; an NSG association is not DPU enforcement. The browser baseline rejects Flat instance creation because each NVL72 compute tray has two managed DPUs. Its FNN/Ethernet Virtualizer Ready responses model API workflows and do not certify native simulator network support. The corresponding workbench examples follow that choice. Your Platform, its Platform Database, bootstrap/runtime work and external DNS/storage services are labeled by ownership; their context links do not invent DSX Services CRUD endpoints.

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

The current API metadata records the infra-controller revision and specification digest in `assets/contract.js`. See [NOTICE](NOTICE) for the source revision. The initial design also inspected DSX Simulation Lab documentation at `9f18dbd17bdb101f41d9810e6dbf98b471c24135`; that earlier documentation is separate from current deployment evidence. The installation step reads the current local DSX Simulation Lab README, combined source-stack guide and generator at checkout HEAD `afc1bf077c1d25de0efd3f966b2a7bce340282de`, including its working-tree content. Source access, exact workshop revisions and a supported dataset are supplied by the instructor. Original source checkouts were not modified.

Refresh the API metadata deliberately after selecting the workshop source version:

```sh
python3 -m venv /tmp/dsx-curriculum-tools
/tmp/dsx-curriculum-tools/bin/pip install pyyaml jsonschema
/tmp/dsx-curriculum-tools/bin/python scripts/extract_contract.py \
  --source /path/to/infra-controller \
  --spec /path/to/verified-deployed-spec.yaml \
  --commit 956544eb66ab86b60df9452d9ec649a711f82304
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

The browser tests use the bundled Playwright path on this workstation; set `PLAYWRIGHT_MODULE` elsewhere. They cover every step and all 119 reference operations, request rejection, injected faults, capstone models, persistence, diagrams, CRUD copying/bindings, observed errors, themes and mobile overflow. Combined-inspector checks cover all twelve desktop layouts, simultaneous explanation/workbench visibility, fixed diagram geometry, component-to-request updates, host/model context, keyboard component selection, guided drafts, collapsed references, navigation and mobile stacking. Full-screen checks cover all eleven API steps, full-screen scrolling, CRUD/guided execution, unchanged drafts/results/parameters, keyboard and focus restoration, route cleanup, and light/dark desktop/mobile layouts. Cloud checks cover owner boundaries, model-specific API links, hardware context, keyboard focus and progress migration. JSON Schema checks cover 14 guided bodies and 43 CRUD bodies with typed placeholders bound. Simulation tests exercise all 119 operations, preview isolation, CRUD readback, the 18-host, 36-DPU identity graph, lifecycle transitions, network models and the complete guided sequence; JSON Schema checks validate request and response bodies. Browser interception verifies that no fetch/XHR or lab API request is sent. These checks establish simulated behavior and payload shape, not live server acceptance, available capacity, artifact bootability or application readiness.

## Connected lab phase

The target and source contract are now selected and read-only observations captured. Before the live capstone, prepare instance types/associations, compute and IP allocations, a bootable ARM64 OS and SSH access. Then validate actual instance boot, guest connectivity and application readiness. An executing adapter should keep credentials outside browser storage, track resource ownership, reconcile ambiguous creates and bound polling.

The course sends live requests through the same-origin NICo proxy. The workshop requires
`isDpfEnabled: true`; requests that disable DPF are rejected. DPF provisioning
must also be enabled at the site and must actually complete. See
[the native acceptance checks](INTEGRATION.md) for the evidence required.
Qualify the selected deployment from its own DPF and NICo evidence. Guest execution,
storage, cooling and UPS behavior require separate checks.

## Lesson network annotations

The live switch diagram reads the configured loopback from `tasks.deploy-devlab.router.router_id`. The fabric router peers with the DPU uplinks using IPv6 link-local BGP. The host diagram reads each modeled BMC endpoint from NICo. container management leases and NICo-facing BMC addresses serve different paths.

The [workshop address plan](assets/guides/workshop-address-plan.html) uses the authored addresses for both DPUs on each of the 18 trays. Read current leases and tenant allocations from the selected deployment.

Select a labeled port to see its role. The host and rack lessons link to the workshop address plan.



Hardware illustrations use native SVG champagne-gold chassis, brushed grain, metallic highlights, dark rack rails and connector wells, with green PCB interiors. The visual finish follows the tray/rack presentation in [NVIDIA’s DGX GB hardware reference](https://docs.nvidia.com/dgx/dgxgb200-user-guide/hardware.html); the NVL72 rack remains the course topology. Material styling applies to physical equipment rather than cloud objects and software components, and stays readable in both themes.

The BlueField lesson and enlarged hardware dialog use a photo-inspired native SVG card with a black PCB, silver port cages, chip packages, passive components, mounting holes and a notched gold PCIe edge. Existing SoC/BMC/port/PCIe callouts, host context, numbering and API bindings are retained. Internal callout positions remain schematic; the reference photo is not used to identify a particular BMC chip or confirm a card SKU. The compact overview rack keeps its simpler card symbols.

## Beginner's training guide

[Your first NVL72 workshop](docs/beginners-guide/README.md) covers rack discovery, both BlueFields on each tray, inventory validation and tenant provisioning.
