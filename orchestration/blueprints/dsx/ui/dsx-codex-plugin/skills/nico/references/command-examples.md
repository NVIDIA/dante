<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Requested command examples

Read only when the user explicitly asks for commands.

## Keep authentication separate from the resource workflow

A saved connection describes how the **agent** authenticates. It does not make
that credential retrieval procedure a prerequisite for the user's NICo workflow.
For ordinary how-to answers, state the required identities/roles and reuse an
existing user login, protected credential source, or privately supplied access token.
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
[Authentication](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico/references/authentication.md#verified-shell-authentication) for credential safety and
the detailed Kubernetes recipe only for that credential source. Put necessary
authentication commands before the requested resource commands without burying the
workflow under a general-purpose login, dependency-check, or diagnostics script.

## Show commands only when requested

By default, explain the workflow, selected settings, result, completion condition,
and useful next step in prose. Do not include curl, shell, or helper commands
in commentary, answers, or generated reports unless the user explicitly requests
commands. A how-to question, setup request, skill invocation,
diagnosis, or execution request alone does not ask for command output. Commands in
skill references support agent execution and explicit command requests; their
presence does not require reproducing them for the user.

When service commands are requested, provide REST API calls using curl. Keep short
authentication prerequisites explicit, define each block's nonsecret settings
locally, and name shared credential inputs.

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
repeat a write just to produce an example.

- Match the effective REST base (including gateway prefix), API segment, org,
  IDs, method, filters, pagination, and body. Use real known values and clearly
  mark genuinely unresolved choices. Capture new IDs from responses, not samples.
- Check REST operations against the deployed schema/docs. Label unverified examples
  honestly and report unavailable REST endpoints without inventing alternatives.
- Show requested raw commands directly in the response. Never ask users to run or
  source a Bash file or depend on a local helper outside the skill. Inline small
  nonsecret bodies; identify required private request/input files and how to
  prepare them without exposing their contents.
  Keep short shared prerequisites explicit. Use shell quoting and JSON/URL encoders
  for user inputs, guard required tokens/IDs, and stop dependent writes on failure.
  Check Bash syntax; syntax validation alone is not an end-to-end API test.
- Keep secrets out of chat, logs, and process arguments. Use a protected credential source or
  private token input; send curl bearer headers through stdin. Retain TLS trust.
  If acquisition uses a subshell, consume its variables in that scope or explicitly
  capture the result; do not leave later blocks depending on expired shell scope.
- Preserve collection coverage: one curl page is not equivalent to `list --all`.
  Follow the endpoint's pagination contract or explicitly show matching pages.
- Identify which system owns each step. Keycloak/other-product operations need
  their own verified interfaces and docs, not invented NICo endpoints. Relevant
  official documentation accompanies the workflow in Resources.
