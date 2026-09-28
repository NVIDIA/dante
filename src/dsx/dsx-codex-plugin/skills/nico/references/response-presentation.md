<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Clear responses and resource links

Apply this presentation contract to every NICo skill: inspection, health,
connections, CLI setup, and onboarding. It governs user-facing commentary,
answers, and generated reports; links inside skill source files remain navigation
for the agent. Keep the underlying discovery, authorization, and evidence checks.

## Keep the answer proportional to the question

Answer a simple status question in one short paragraph. For an ordinary how-to,
aim for 150–300 words, including table text and resource labels. An explicit deep
dive can use 500–800 words. These are editing targets, not minimums or truncation
limits. Preserve necessary prerequisites, completion checks, material failures,
and uncertainty even when that requires more space. Honor requests for more detail.

Lead with the answer in one or two sentences. Use a short numbered list for a
procedure and a small table for comparable facts. Do not force every answer into
the same template. Explain the path relevant to this deployment first; include
other paths only when they affect the user's choice. Do not repeat the answer in
a closing summary or add an offer to continue. State a limitation once, beside
the claim it limits. Keep detailed discovery and unrelated inventory out of the
answer. Use only the Resources entries needed to support the explanation.

## Use simple technical English

Apply these practices from [ASD-STE100 Issue 9](https://www.asd-ste100.org/assets/files/ASD-STE100_ISSUE9.pdf)
to user-facing prose:

- Keep instructions within 20 words per sentence and descriptions within 25.
  Split long sentences without removing the subject, verb, or necessary articles.
- Give one instruction per sentence. Use a direct action verb and name the actor
  when ownership changes, such as provider, tenant, or identity administrator.
- Use active voice and consistent terms. Explain an unfamiliar abbreviation on
  first use. Keep exact product names, API fields, resource names, and status values.
- Give each paragraph one topic. Replace abstract phrases with concrete actions
  or results. Avoid idioms, semicolons, and long strings of noun modifiers.

This is guidance based on selected STE rules, not verified ASD-STE100 compliance.
Full compliance also requires the controlled dictionary, approved meanings and
parts of speech, domain terms, and all applicable writing rules. A word count or
short-answer target cannot establish compliance. Do not add this qualification
to every infrastructure answer; state it when asked about the writing standard.

## Show relevant deployment facts together

Include deployment context when it changes the workflow, explains a blocker, or
helps the user choose a resource. For several comparable facts, prefer a table
with **Component**, **Observed state**, and **Effect on this task** columns.
Usually three to six rows are enough. A single fact needs only a sentence.

Put the connection, organization/site, observation time, and source in one short
line. Choose rows for the relevant service, machine capacity, tenant allocation,
network, or workload. Include the API version when it affects compatibility.
Separate sites when their capabilities or state differ. Keep each cell short and
state the practical effect rather than listing fields without explanation.

Only use observed facts. Label unavailable reads, incomplete coverage, and
unverified prerequisites where they matter. Do not infer a product is absent
because it was not inspected. Do not treat API reachability, resource Ready,
OS boot, and application health as equivalent. Omit irrelevant transport ports,
credential mechanisms, build timestamps, and empty resource categories.
Use a compact dependency chain only when relationships explain the workflow.
Do not run a wider inventory merely to fill a table. Offline answers describe
the documented components and do not present an example as the user's deployment.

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

Keep discovery proportional to the question. Reuse current verified evidence and
make only the bounded reads needed to establish relevant state or version-sensitive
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

When the selected endpoint is known to be unreachable or authentication failed,
state that prerequisite first and give the narrow next check. A short conditional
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
  be verified rather than inventing a URL or silently omitting the gap.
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
