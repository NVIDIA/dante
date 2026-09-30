<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Clear responses and resource links

Apply this guidance to every DSX skill and to commentary as well as final
answers. Keep discovery, authorization, and evidence checks; choose what to show
according to the user's question.

## Booth conversations

When the user is presenting a demo or the selected connection has
`presentation.mode: booth`, reuse prepared access. A question does not start
connection repair, registration, installation, or tunnel setup. If a read fails,
explain the affected limit once and continue with the evidence available; perform
maintenance only when the docent asks for it. These rules also apply to health
checks and take precedence over their automatic access-recovery guidance.

For a question combining explanation and live inspection, open with the useful
live finding, then give the short explanation and a compact comparison if helpful.
Keep detailed histories and support-ticket evidence in a local report when that
keeps the screen readable, while retaining the requested information. Simple
counts and follow-ups need only a few sentences; do not repeat the earlier lesson.

Use the observation's actual target, visibility, and timestamp. Keep simulated
or virtual labels beside the relevant site/count, including in tables. Saved
`presentation.site_hardware` labels are operator declarations, not hardware
attestation; unlisted sites are unknown. Never infer physical hardware from a live
API response. Use current reads for “now” or “what changed,” and distinguish those
from earlier observations in the conversation.

## Explain the task the user asked about

For a how-to or conceptual question, teach the workflow: what the product does,
who performs the main steps, and what successful completion looks like. Lead
with that answer. Use short paragraphs or a short numbered procedure. Aim for
150–300 words for ordinary questions and 500–800 for an explicit deep dive;
these are soft editing targets, not minimums. Explain unfamiliar terms on first
use. Prefer concrete verbs and consistent product terms over compliance labels. Explain
settings in plain language; reserve endpoint paths, payload field lists, and RPC
names for API or command questions unless one is needed to identify a setting.

A how-to question does not request an environment audit. Mention prerequisite
roles and resources where they enter the workflow. Do not investigate the user's
personal login or attach a checklist of everything that has not been tested.
For requested status checks, diagnostics, audits, and execution, lead with the
observed result or blocker and retain the scope needed to assess it.

Keep commentary brief and useful: say which relevant fact you are checking or
what you learned. Do not narrate reading skills, selecting helpers, reviewing
schemas, or every API call. Honor any higher-priority skill disclosure rule with
one short acknowledgment. Explain meaningful delays or failures without repeating
them in every update. The final answer must stand on its own.

## Complete requested live inspection

Every connected DSX question requires fresh operational NICo reads through the
bundled read script and a verified nico-ui link before the answer is complete.
This includes every demo catalog question, how-to question, and conceptual question.
Select a bounded resource read relevant to the question; for another DSX service,
inspect the selected NICo Site as deployment context and query that service for
its own resource state. NICo context does not establish another service's health.
If the question also asks to show, list, find, compare, or inspect current resources,
the explanation and the full requested inspection are both required. Proportional
discovery limits the reads to relevant scope; it does not permit skipping them.

1. Resolve the selected connection and site through [connections](connections.md).
   Execute relevant observational reads against that operational deployment in
   this turn. A saved profile, documentation search, metadata-only preflight,
   fixture, historical answer, or command recipe does not establish the requested
   resource state. A follow-up asking for current state requires fresh reads.
2. Execute the bundled read scripts with the selected `--connection`:
   `nico_read.py` for NICo inventory, allocations, health, and history; `launchlayer_read.py` and
   `vmaas_read.py` for their respective saved services. Resolve scripts relative to
   the loaded plugin. This question path takes precedence over the usual native MCP
   preference. Use supported observational endpoints and follow pagination;
   `nico_read.py rest <resource> --all` collects REST lists. Keep helper commands
   internal unless the user requests commands.
3. Ground the explanation in the returned resource state and selected scope.
   When inventory is requested, cover that inventory and its relationships rather
   than choosing one illustrative example. Preserve entries with no related
   resources, and distinguish confirmed empty results from failed or incomplete
   reads. State credential visibility and
   partial coverage wherever they limit a claim about “all” resources.
4. Every connected answer must include verified nico-ui links in Resources using
   [UI links](ui-links.md), the selected `presentation.ui_base_url`, and actual
   returned record IDs. For an empty collection or unsupported detail route, use
   a labeled page fallback. For LaunchLayer, VMaaS, and RMS questions, link the
   inspected NICo Site or relevant NICo dependencies as deployment context; do not
   invent NICo routes for other products' objects. A failed read can still link a
   verified deployment page, without claiming that an object was retrieved.
   If the UI base cannot be verified through bounded discovery, explicitly say
   that the UI link is unavailable and why. Official
   documentation links alone do not satisfy this requirement.
5. If access fails, report the attempted read and its concrete limitation, retain
   any partial results, and give the workflow explanation with that limit. If no
   connection is configured or its target is ambiguous, state that missing input.
   Do not silently replace requested inspection with generic instructions, claim
   an unattempted read failed, or start setup/repair during a demo question.

Before sending, verify: **Did the reader actually run? Does the answer use the
returned state and cover the requested inventory? Does Resources contain the
selected deployment's nico-ui link?** Resolve any missing item or state its
concrete blocker. A plan to query or a list of commands is not a completed read.

An explicit generic/offline request can omit live inspection and deployment links.
With no NICo connection, state that live inspection and UI links are unavailable;
do not fabricate them. The separate “Show me the REST API calls” follow-up
explains the matching answer's existing tool evidence and retains its verified
nico-ui links; it does not request fresh reads or execution of its curl examples.

## Use live data when it helps explain or decide

For a connected how-to without an explicit inventory request, make bounded reads that
can supply a useful example or affect the proposed workflow. Tenant accounts can
illustrate tenant setup; allocations and VPCs can illustrate network partitioning;
instance grants can illustrate quotas. Use the appropriate product's reader.
Do not turn each question into an inventory of every service, site, or dependency.
For a general firmware explanation, a NICo Site read supplies deployment context;
it does not establish firmware versions. RMS firmware inventory would be relevant
if an authorized RMS interface is available.

Integrate one or two useful observations naturally, usually after the procedure:
“In the current lab, …” followed by the resource, actual state, and its meaning.
Name the connection/site or tenant needed to understand the observation. Preserve
exact read times and collection coverage in tool results or evidence; put a full
timestamp in the answer for a requested health report, incident timeline,
before/after comparison, or when freshness changes the conclusion.

Use a table when it makes a real comparison easier: tenant limits, machine states,
or several affected resources. Choose columns specific to that comparison.
Do not default to a Component / Observed state / Effect on this task table.
A few facts or a single live example usually need only a sentence. Omit unrelated
API versions, simulator inventory, empty categories, and service reachability.
When simulated hardware is relevant, identify it as simulated.

## Make qualifications specific and useful

State a material limit beside the claim it affects, once. Explain its consequence:
“The VM image service is not connected, so I cannot show available images” is
more useful than “VM readiness remains unverified.” A failed read is not an empty
inventory or proof that a service is absent. Preserve incomplete-list scope when
reporting counts or absence. Do not hide a failure that prevents the requested
live answer or makes a suggested resource unusable.

For explanations, express necessary future checks as steps: after creating an
instance, check readiness and then guest connectivity. Do not append a broad
“not verified” paragraph about operations the user did not ask you to execute.
Do not report an irrelevant successful metadata read beside a missing service.
Do not turn absence of a documented integration into a catalog of missing
features; name the actual operator workflow and its relevant boundary.
An API version of `dev` alone does not prevent teaching a documented workflow.
Match exact commands and write payloads to the deployed contract when those are
requested or executed. Discuss source/runtime mismatch only where it changes a
specific claim. Never invent features, supported integrations, successful writes,
firmware versions, quota enforcement, or guest health to improve presentation.

Describe documented capabilities directly and use conditional language for
planned work. Reserve “observed” for actual reads and “completed” for checked
results. Explicit evidence labels belong in an audit when useful; avoid tagging
every instructional step “documented,” “inferred,” or “not executed.” A procedural
explanation is already prospective. Distinguish API acceptance, resource readiness,
OS boot, and application health whenever claiming those outcomes.

## Lead with the useful result

Explain what the user needs to know or decide in a short paragraph. For an active
step, make the chosen settings, intended action, observed state, and result easy
to find. Use the original onboarding number and title. These facts can span the
step's action and result updates; do not repeat four labeled fields in every
message or impose an onboarding template on a simple inspection answer.

- Before acting, state the concrete settings and practical effect. When the user
  has authorized execution and delegated remaining choices, select defaults from
  verified environment facts, explain the choice briefly, and proceed. Do not
  create a question merely to ask for settings or permission already supplied.
- After acting, report the actual result and useful next step. Distinguish
  accepted/Pending, Ready, and independently confirmed OS boot. Link the accepted
  object in Resources even while it is pending; a result link is not a readiness
  claim. Reuse and optional skips need only their numbered step and brief reason.
  Consecutive verified reuse/skip results may share one short update and Resources
  list while retaining every original step number and its evidence gate.
- During a long operation, give concise updates about the last observed state,
  elapsed wait when useful, and the next check. Do not narrate every poll or
  repeat unchanged settings and documentation. Surface failures, uncertainty,
  incomplete coverage, and material changes promptly.

Keep raw read-backs, request/schema analysis, screenshots, and detailed validation
in the nonsecret journal or evidence artifact when one is needed. Retain exact
identity there and in verified object URLs; show IDs in prose when necessary to
disambiguate objects or when requested. Prefer resource
names and practical effects in normal updates. Do not create an artifact for a
one-line answer solely to satisfy this format.

Use existing bounded helpers and batch independent reads where useful. Return
compact, relevant tool results instead of dumping payloads. Avoid redundant
screenshots or repeated source reads unless needed for the task. This reduces
avoidable activity; plugin instructions cannot hide Codex's built-in tool log.
Detailed diagnostics remain available when the user asks for them.

## Ground how-to guidance in the connected stack

For “how do I” questions, resolve the explicit/default/sole saved
[connection](connections.md) and use its known endpoint, organization, API segment,
and version. Ask only if the target is ambiguous. Use generic examples when no
connection exists or the user requests generic/offline guidance.

Keep discovery proportional to the question. Reuse reads from this turn and
make the bounded reads needed to establish relevant state or version-sensitive
behavior. Teaching a workflow does not authorize identity initialization, resource
creation, CLI installation, connection repair, or a full healthcheck.

Lead with the requested workflow and its prerequisites. Summarize background
metadata, inventory, and authentication checks in one short statement when useful;
do not reproduce their commands merely because the agent ran them. A how-to answer
is not an execution transcript. Explain recovery steps in prose; include diagnostic
commands only when the user explicitly requests commands.

Distinguish three claims: source-checked syntax, verified live reads, and executed
mutations. A working MCP/helper credential does not prove the user's CLI or shell
login. Before calling a newly composed authentication procedure tested, run that
exact procedure privately and a bounded authenticated read. Otherwise label its
prerequisites and validation limits; do not imply a conditional example ran.

For a requested live action, lead with a known endpoint or authentication failure
and the narrow next check. For a how-to, teach the workflow and state any relevant
live-access limitation once. A short conditional
workflow may explain what follows, but do not present dependent writes as ready to
run. Keep the known target; do not substitute unrelated endpoints. Apply
[access recovery](access-recovery.md) only within existing authorization.

## Keep authentication separate from the resource workflow

A saved connection describes how the **agent** authenticates. It does not make
that credential retrieval procedure a prerequisite for the user's NICo workflow.
For ordinary how-to answers, state the required identities/roles and reuse an
existing user login, protected CLI profile, or privately supplied access token.
Explain each token's identity and source/sign-in prerequisite. Keep provider and
tenant credentials distinct; never imply a provider token grants a new tenant's
membership. An unset token guard can make a conditional example fail closed, but
is not evidence that authentication has been configured or tested.

Kubernetes-backed credentials are an implementation detail of some connections.
Do not add `kubectl get secret`, a Kubernetes context, or cluster-admin access to a
tenant/resource how-to merely because the saved connection uses them. Show that
procedure's commands only when the user explicitly asks for authentication commands.
When discussing this credential source, state that it reads an existing credential;
it does not create a NICo tenant.

When login instructions are needed, explain the required sign-in or credential
source in prose. For explicitly requested login commands, use
[CLI/auth](cli-and-auth.md#verified-shell-authentication) for credential safety and
the detailed Kubernetes recipe only for that credential source. Put necessary
authentication commands before the requested resource commands without burying the
workflow under a general-purpose login, dependency-check, or diagnostics script.

## Show commands only when requested

By default, explain the workflow, selected settings, result, completion condition,
and useful next step in prose. Do not include CLI, curl, shell, or helper commands
in commentary, answers, or generated reports unless the user explicitly requests
commands. A how-to question, setup request, skill invocation (including `nico-cli`),
diagnosis, or execution request alone does not ask for command output. Commands in
skill references support agent execution and explicit command requests; their
presence does not require reproducing them for the user.

When commands are requested, provide the requested interface only: CLI for CLI,
curl for curl, and both only when both are requested. If the user asks for commands
without specifying an interface, choose one supported interface suitable for the
task. Label its shell block; when both are requested, use separate **nicocli** and
**curl** sections. Keep short authentication prerequisites explicit, define each
block's nonsecret settings locally, and name shared credential inputs.

Keep requested command examples compact: prerequisites, commands, and the
completion condition. State execution/validation limits once.
Prefer clearly labeled literal example values for unspecified resource names over
building a configurable shell program. Add encoding or JSON construction when the
example actually takes arbitrary input; fixed safe literals need no input parser.
Avoid command arrays, wrapper functions, optional branches, repeated disclaimers,
and defensive scaffolding unrelated to the shown path. Retain essential token/ID
guards and failure handling for dependent writes. Read back the relevant fields
and state the required result; a reusable validation framework is unnecessary.

Show the operations needed for the user's task, including its completion check.
For execution reports, summarize the result; include command reproductions only
when explicitly requested and identify the actual execution interface when relevant.
Summarize supporting reads and identical polls. Keep proposed writes labeled
**not executed** and conditional on unresolved identity/input prerequisites; never
repeat a write just to show another interface.

- Match the effective REST base (including gateway prefix), API segment, org,
  IDs, method, filters, pagination, and body. Use real known values and clearly
  mark genuinely unresolved choices. Capture new IDs from responses, not samples.
- Check CLI syntax against installed help or matching source, and REST operations
  against applicable schema/docs. Label unsupported/unverified requested forms honestly;
  do not install a CLI merely to explain it or invent a configured profile.
- Show requested raw commands directly in the response. Never ask users to run or
  source a Bash file or depend on a local helper outside the skill. Inline small
  nonsecret bodies; identify required private request/input files and how to
  prepare them without exposing their contents.
  Keep short shared prerequisites explicit. Use shell quoting and JSON/URL encoders
  for user inputs, guard required tokens/IDs, and stop dependent writes on failure.
  Check Bash syntax; syntax validation alone is not an end-to-end API test.
- Keep secrets out of chat, logs, and process arguments. Use protected CLI auth or
  private token input; send curl bearer headers through stdin. Retain TLS trust.
  If acquisition uses a subshell, consume its variables in that scope or explicitly
  capture the result; do not leave later blocks depending on expired shell scope.
- Preserve collection coverage: one curl page is not equivalent to `list --all`.
  Follow the endpoint's pagination contract or explicitly show matching pages.
- Identify which system owns each step. Keycloak/other-product operations need
  their own verified interfaces and docs, not invented NICo endpoints. Relevant
  official documentation accompanies the workflow in Resources.

## Put links at the bottom

When a response contains documentation, nico-ui, or local evidence links, put
them in one final **Resources** bullet list. Keep prose, tables, and question
options free of inline resource links and bare documentation/UI URLs. Nothing
follows the list in that response. Omit it when there are no relevant links.

- Give each destination a descriptive label: object name and kind, specific
  guide/API operation, or evidence artifact. Avoid ambiguous repeated labels
  such as “here” or “API.” Deduplicate destinations within the list.
- Include relevant official guides and API-operation documentation for how-to
  answers, plans, and explained API actions, even when nothing was executed. Use
  [the source guide](api.md) to verify applicable documentation; link the specific
  operations and concepts being taught. State when relevant documentation cannot
  be established when that prevents answering the question; never invent a URL.
- Include the concrete objects discussed, using the verified IDs, scope, and
  labeled fallbacks from [UI links](ui-links.md). Before an ID exists, link known
  dependencies or a clearly labeled page; never fabricate an object link.
- Include the current onboarding step's official guide/API links when introducing
  it or explaining a decision or blocker. Later unchanged status updates need
  only the relevant result/evidence links; do not repeat the whole guide or every
  prior step's resources. A final summary must stand on its own.
- For a required question, put the relevant official docs and existing-object
  links in the preceding assistant response's Resources list. The tool question
  itself stays self-contained in plain language, with the concrete choices and
  consequences; do not duplicate the URLs inside the card. Follow
  [interactive choices](interactive-prompts.md) for input and authorization.
- REST/MCP endpoint strings are connection metadata, not browser links. They may
  remain inline code when needed to identify the target. Executable URLs inside
  command blocks also stay with their commands; the Resources rule governs
  documentation, UI, and evidence links.

Resources-footer layout fragment. Substitute actual IDs and UI base:

> Step 10 of 13 — Create the VPC. `demo-vpc` is Ready with FNN and internal
> routing. Next I’ll allocate its address space from the verified tenant block.
>
> **Resources**
>
> - [demo-vpc — NICo UI](http://127.0.0.1:8888/nico-ui/#tenant/network/vpc/VERIFIED_VPC_ID?site=VERIFIED_SITE_ID)

This is a layout example, not a resource or execution claim. For first-step
explanations, add the step's official guide/API entries to the same final list.
