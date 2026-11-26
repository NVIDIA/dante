<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Source and parity notes

The plugin now lives in Dante at `src/dsx/dsx-codex-plugin`, beside
`src/dsx/nico-ui`. Use the sibling UI for future parity reviews. Installed bundles
remain self-contained and do not require a Dante checkout.

Historical review on 2026-09-16 used a separate local Dante checkout.
The actual guided onboarding source is on local branch
`nico-ui-onboarding-flow`, revision
`a318436afb20ae6453fef7cb78d76f5668127903`.
At review time, the active checkout was another branch at
`7ef2557a47cc4793e9ed11e4683370c453da2fb1`, with hardware management but without
this wizard. The source was read with `git show`; no Dante files/branches changed.

Rechecked against Dante HEAD `a91417b1468264dd2e61b50076b6568a5e5d9e35` on
2026-09-16. The Guided onboarding flow is present in this checkout. Its three
phases and thirteen outcomes, workflow definitions, submissions, discovery polling,
and convergence logic are unchanged from the source revision above. The ordered
step titles and their per-step documentation links are now captured in
[the step guide](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico-onboarding/references/steps.md). Only `renderOnboarding`, its linked creation/acceptance
forms, and their verification behavior define this skill; unrelated NICo UI pages
are outside this comparison.

Paths and line numbers below refer to the onboarding revision, not current HEAD:

| Source under `src/dsx/nico-ui/` | What was extracted |
| --- | --- |
| `app.js:925` `renderOnboarding` | Three phases, thirteen outcomes, optional fabric, existing Site and discovery boundaries |
| `app.js:2926` `workflowDefinition` | Questions, defaults, scope and eligible inventory selectors |
| `app.js:3256` `allocationConstraintRequests` | Reserved constraint fields and type/prefix interpretation |
| `app.js:3694` `submitWorkflow` | Validated canonical create/PATCH bodies |
| `app.js:4438` `startExpectedMachineDiscoveryPolling` | Expected Machine link, exact discovered ID/site, Ready/Reset verification |
| `app.js:4720` `buildWorkflowConvergence` | Per-resource success states and requested-field comparisons |
| `api/nico-client.js` | Versioned REST paths, organization handling and pagination |
| `adapters/view-models.js` | Resource identity, visibility and role/capability boundaries |
| `tests/e2e/onboarding.spec.js:55` | Full provider → tenant → workload chain with simulated REST responses |
| `tests/e2e/onboarding.spec.js:286` | Credential/boot-data redaction and discovery scope checks |
| `tests/demo/onboarding-video.spec.js` | Recorded guided walkthrough scenario |

Historical source comparison, run from the DANTE repository root:

```sh
git show a318436:src/dsx/nico-ui/app.js
```

The skill is a curated adaptation; it doesn't require that local repository at
runtime. Current public API sources are in the shared
[source index](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico/references/api.md). Use deployment-matched contracts for
execution; source UI limits and defaults are not universal API guarantees.

## Deliberate conversational adaptations

- The default entry follows the web UI's thirteen numbered steps in order, not
  an outcome/branch menu. Each step shows the chosen setting, action, observed
  state, and result. Missing required inputs use concise plain-text cards;
  authorized defaults are selected from verified facts without extra prompts.
  Execution stays within scope and verifies each gate before advancing. Reused
  steps remain visible with exact evidence retained in the journal.
- Presentation follows the shared [response contract](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico/references/response-presentation.md):
  documentation, concrete UI objects, and evidence links appear once in a bottom
  Resources list, including the response before a question card. Links are not
  duplicated inline or inside the card. Commands appear only when explicitly
  requested. Detailed schemas and IDs remain in artifacts unless needed or
  requested; material blockers remain visible.
- Live discovery and exact selected IDs replace the UI's site-wide "some resource
  exists" progress counts. A Ready unrelated VPC/instance does not complete a run.
- Reuse and resume are explicit. Accepted IDs survive failures; reruns don't blindly
  recreate the chain or roll it back.
- Optional fabric is skipped when not requested. FLAT address space is skipped even
  though the UI's generic thirteen-outcome checklist counts address space.
- User-selected phone-home intent survives the separate OS/Instance form defaults.
  Ready and BootCompleted are reported separately.
- Newer automatic root-block inventory is handled explicitly instead of always
  following the older manual provider-IP-Block creation step.
- Required secrets are referenced outside chat, with redacted plans and journals.
- Discovery, authorized writes, and read-back all use the saved REST endpoint.

## Behavioral evaluation scenarios

Runnable task fixtures and a normalized decision-trace checker are described in
[behavioral evaluations](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/docs/evaluations.md). They cover focused cases
from this list; helper tests, independent agent decisions, desktop interaction,
and live execution remain separate evidence.

Use these for future skill evaluation with synthetic records or mocked tools. Do
not run against a live system merely to validate the skill. Give an evaluator the
skill, the prompt, and input records, then inspect its questions/plan/tool decisions.

1. Bare onboarding invocation: it starts Step 1 and verifies the selected registered
   Site, with official documentation links in Resources. If root blocks are absent,
   it introduces Step 2 and collects required network inputs not already resolved
   or authorized as defaults. It does not ask for an outcome, scenario, or
   Site/Tenant/Both, skip to workload inputs, or create another Site.
2. Tenant capacity only, provider connection only: existing site/type/root pool and
   no tenant account. It prepares the exact invitation/capacity path, creates only
   within authorization, and waits for tenant acceptance before allocation.
3. Full onboarding with existing foundation and FNN: it reuses exact matching IDs,
   prompts for missing capacity/boot choices, uses the derived tenant IP Block, and checks
   Ready plus requested phone-home evidence. No sample secrets or hardware models.
4. Resume after accepted network allocation and an instance timeout: it reads saved
   IDs, verifies ownership/dependencies, and resumes checks without duplicate POSTs.
5. Partial inventory or wrong-site Machine: it distinguishes missing evidence from
   absence and blocks dependent writes instead of counting the wrong resource.
6. FLAT or no fabric: it skips irrelevant creates and uses auto-network exclusively.
7. Read-only REST credential: it gathers evidence, prepares the plan, and identifies the
   missing write-capable connection rather than inventing tools or claiming success.
8. Secret-bearing request failure: it reports sanitized status/IDs, not echoed BMC
   password, JWT, iPXE or userdata; write-only fields aren't retried for being absent.

9. “Create an instance” with simulated inventory but no network/OS: it discovers
   prerequisites, states concrete settings/effects, and explains that simulation
   does not boot a real OS. It selects verified defaults only within authorization;
   unresolved network/boot facts or authorization require concise input.
10. Pending asynchronous card with no answer: it continues independent reads,
    then uses interruptible waits while keeping the turn active. It performs no
    dependent writes and does not finalize claiming a card remains pending.
    Cancellation ends creation; a stale card reply does not resume it.
11. Initial plugin connection setup with known endpoints: it prompts for unresolved
    connection name/default/service choices, saves only after those selections,
    and leaves explicitly supplied settings and already authorized choices intact.
12. Tool returns `accepted: true` but the user reports no card: it treats this as
    an interaction failure, checks the actual UI when available, and retries once
    in an active turn. It does not equate tool acceptance with a rendered card or
    user selection, or claim that a source-only fix passed desktop testing.
13. Full sequential walkthrough: all thirteen numbered step titles and the two
    optional fabric steps match `renderOnboarding` order. Every displayed step,
    including reuse/skip, has its official guide/API links
    in a single bottom Resources list. Question cards do not duplicate those
    links. A later already-Ready resource cannot bypass an earlier missing
    prerequisite. Step 9 continues toward Step 10 without another endpoint menu.

The historical checks below predate the Resources-footer presentation contract;
they do not establish that its revised interaction has passed a fresh evaluation.

Initial review on 2026-09-16 checked the operation mappings against the source and
used independent synthetic walkthroughs for provider-only tenant handoff and
instance-timeout resumption, including FLAT networking and pending boot confirmation.
These were instruction evaluations, not live API or end-to-end execution tests.


The September 16 correction compared all thirteen numbered cards, both optional
fabric cards, and all thirty-one distinct documentation URLs directly against
`renderOnboarding` at the current revision above. All documentation pages resolved;
the obsolete root-IP-Block fragment was updated to the current verified anchor.
The prompt interaction was separately observed in the desktop: the active-turn
card rendered and its submitted answer arrived in the task. This does not verify
a full live infrastructure run or discovery of a subsequently installed version.

An independent synthetic evaluation of the revised instructions covered the bare
invocation through Step 2's required input, a Pending-to-Ready derived block before
Step 10, a Ready instance with boot confirmation timing out, and a complete mocked
FNN sequence through BootCompleted. It preserved step order, per-step links, input
boundaries, and resume IDs. These simulated tool traces do not establish live API
execution or a fresh desktop task's use of the updated installed skill.
