# Starter-pack analysis and curriculum design

This document records the original design. The October 17 live comparison and deployed API contract are documented in [DEPLOYMENT_ALIGNMENT.md](DEPLOYMENT_ALIGNMENT.md); that assessment supersedes initial compatibility assumptions.

## Assessment

The intended conference is **GTC 2027**. The supplied PDF uses FTC in its title and filename; that naming error is not carried into the curriculum.

The four-page `ftc_2027_dsx_simulation_workshop_starter_pack.pdf` is a research/source index and proposed conference syllabus scaffold. It is not an API reference or a complete workshop. Its strongest reusable structure is audience/prerequisites → architecture → environment → integration → validation → capstone. The embedded ready-to-paste prompt is document content; the governing task here is the user's request for an interactive HTML curriculum.

Page 2 mentions a workflow diagram and architecture image, but neither image is embedded in the supplied PDF. The linked editable deck was read separately and provides the missing developer journey. No source document was edited.

## Examples actually used

| Source | What was inspected | What was adapted |
|---|---|---|
| Editable AI Factory developer deck | Drive text extraction | Context, lab preparation, component onboarding, software development; separate StratumSIM and vmctl backends |
| Berlin simulator demo script | Drive text extraction | Inventory, rack context, DSX Services/RMS boundaries, tenant instance/HTTP example, Kubernetes health, final hardware verification |
| Spark/Station standup notes | Drive text extraction | Evolving integration reality, backend/network gaps, capability and acceptance gates |
| DEVTECHEP-1273 | Direct Jira issue read | Supported-capability matrix, reproducibility, reset and evidence requirements |
| NVIDIA DSX overview | Confluence page 3706232106, v24 | Facilities/hardware/software layers and simulation context |
| Academy AI Factory Deployment outline | Public outline | Foundation, bringup, validation sequencing and prerequisite clarity |
| DSX Services local source | OpenAPI, auth, example workflows and curl snippets | Actual paths/verbs, request properties, roles, network-model semantics |
| DSX Simulation Lab local source | StratumSIM README and workflow | Generated workspace path, separate workflow family, no VM lifecycle in StratumSIM-only, evidence/reset boundaries |

The remaining SharePoint references, internal Academy/FSI catalogs, GitLab notebook MR, roadmap transcript and blueprint articles were not read. The HTML source ledger explicitly records that boundary. No official NVIDIA course accreditation, product roadmap commitment or production-readiness claim is implied.

## From hardware to a cloud product

The course should make every component answer three platform questions: what capacity or capability can be offered, which system owns its lifecycle, and what observations justify offering it to a tenant?

| Component | DSX Services interface used in the prototype | Acceptance beyond a request |
|---|---|---|
| Host / CPU / GPU | Expected Machine; Machine; health report | Identity, discovered capabilities, lifecycle and health agree; GPU execution needs real support |
| BlueField / host NIC | DPU collection; host-associated DPU view | Host relationship and network configuration; verify actual isolation separately |
| NVSwitch / fabric | Expected Switch; backend rack profile; rack views | Supported topology/profile and backend evidence; no fabricated Ethernet configuration API |
| Power shelf | Expected Power Shelf; rack power | RMS/task completion and subsequent state; no facilities performance claim |
| Rack | Expected Rack with required rackProfileId; validation/tasks | Valid backend profile, supported members/manufacturers, successful observed reconciliation |
| Ethernet tenant network | VPC; VPC Prefix or Subnet | Ready resources and matching interface type; actual data-plane probes |
| Storage | Partner API/CSI integration contract | Mount, persistence, tenant boundary and failure recovery on a real service |
| Cooling / busbars / backup power | Capability inventory only | Explicit future backend interface and evidence, not a guessed DSX Services endpoint |

The API's presence establishes a simulated surface. It does not prove that the selected backend/dataset implements the operation.

## Interaction design

The implemented loop is component selection → short contextual guide → editable guided request → recorded progress. Each step has Learn and a workbench; separate Diagnose, Verify and knowledge-check sections have been removed. Requests use source-derived operation metadata. Browser outcomes use an explicit simulated envelope, never a fake successful DSX Services response. This keeps the first version usable offline while retaining a path to a connected lab.

A network-model plan builder makes one integration decision visible: FNN creates VPC Prefixes, Ethernet Virtualizer creates IPv4 Subnets, and Flat needs neither. Tenant intent is converted into an ordered resource plan. The plan highlights substitutions from returned resource IDs, active account/allocation prerequisites, bounded reconciliation, ownership and reverse-order cleanup.

The first executable service exercise should adapt the Berlin two-worker HTTP example: provision two backend-supported guests, run a small HTTP service on worker 1, call its discovered private address from worker 2, and capture both response and server log. Do not copy the demo's fixed IP address. A second tenant should fail an explicitly disallowed connection through the selected policy enforcement path. StratumSIM-only does not establish either result.

## Incremental implementation path

The current implementation has eleven steps, including tenant capacity and OS/access, plus a shared logical resource explorer. See README.md for the current sequence; the original increments below retain the design history.

1. **Original delivery: browser curriculum.** Nine steps; editable API templates; source-derived request checks; failure rehearsals; quizzes; progress; capability/source ledger; capstone plan export.
2. **Dataset-specific instructor pack.** Select target/backend, pin source/images, validate supported component inventory, supply correct external rack member IDs/profile and expected observations. Rehearse installation, full lifecycle and reset; document timings and gaps.
3. **Read-only lab observation.** Add an instructor-owned adapter with credentials outside the page. Retrieve real resource/task states, label source and timestamps, and retain useful API errors. Keep the existing rehearsal usable when the lab is unavailable.
4. **Minimal custom Platform provisioner.** Translate one tenant request into network/instance resources. Maintain an Platform Database and bounded polling. Reconcile ambiguous creates rather than assuming idempotency support. Delete only resources owned by that request/session.
5. **Optional Platform service.** Bootstrap a chosen runtime on verified executable guests, deploy a small HTTP application, test readiness/connectivity/isolation and controlled failure recovery. Separate API Ready from application Ready in both UI and grading.

## Instructor preparation and reset

Before class, verify dedicated-host ownership, architecture, SSH and permitted source/image access; prebuild/pull exact images; run the chosen canonical DSX Simulation Lab generator/workflow; validate services and backend probes. Record terminal run result, dataset inventory, source revisions/digests and endpoints. The quick live demonstration assumes this preparation has already completed.

Browser reset clears only local learning progress. Connected cleanup must delete only resources recorded as owned in the Platform Database and wait for asynchronous deletion. DSX Simulation Lab warm/full destroy are instructor environment operations for dedicated labs, not student reset buttons; inspect the selected workflow's documented retention/removal behavior first.

## What remains unverified

The original design phase did not test a running deployment. The later October 17 assessment verified the running site's GET inventory, selected services and exact source/specification revision; see the deployment assessment and captured responses. Tenant writes, full rack reconciliation, guest OS boot, Platform application readiness, network isolation, storage and physical hardware behavior remain unverified. Browser tests and request-schema checks do not establish those outcomes.
