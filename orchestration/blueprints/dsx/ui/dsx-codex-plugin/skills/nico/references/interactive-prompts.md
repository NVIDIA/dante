<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Interactive choices

Use this contract when a NICo task needs information, a choice, or authorization.
Discover facts first, present concrete choices, then act on the user's answer.
Reuse settings and authorization already supplied. An unambiguous read-only query
or a fully specified authorized action needs no artificial question. Apply
[clear responses and resource links](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico/references/response-presentation.md) to the surrounding
conversation and keep the question focused on the actual missing decision.

If the user authorizes execution and delegates remaining settings to sensible
defaults, discover suitable values, briefly state the choices and effects, and
continue without a question card. This delegation does not establish missing
facts, select an ambiguous deployment, supply credentials, or expand the allowed
mutations. Ask only when a required choice cannot be resolved within that scope.
Do not manufacture cards and answer them yourself to simulate interaction unless
the user explicitly requested that demonstration.

## Ask through the available input tool

- Prefer `request_user_input_async` when available and permitted. Use another
  input tool only within its permitted uses; `request_user_input` cannot collect
  permission or approval. If no eligible tool exists, report the missing interaction
  capability and pause dependent work. There is no inline-question fallback.
- Put the complete question, context, and choices in the tool call. Do not ask or
  repeat questions in commentary, final prose, tables, or blockquotes.
- Before the question, give any needed explanation followed by a final Resources
  list with official documentation relevant to the decision. For onboarding, use the
  current step's guide/API destinations from
  [the step guide](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico-onboarding/references/steps.md). Deduplicate links;
  do not repeat every dependency's documentation merely because it is named.
  Before creation, link known dependencies rather than inventing an object ID.
- Keep the tool question and options in plain language without Markdown links or
  URLs. It must identify the decision, concrete settings, and consequences without
  requiring the user to open the resources. The preceding Resources list supplies
  references; do not duplicate them in the question or inline prose.
- Offer one focused decision, or up to three related questions. Explain the effect
  before identifiers; use eligible live resources as choices. Recommendations must
  specify actual values and consequences, not blanket permission to choose defaults.
- Collect protected file paths or credential-source references, never tokens,
  passwords, private keys, iPXE, or cloud-init contents. Input tools collect text;
  do not ask users to upload files or screenshots through them.

## Preserve answers and the pending question

A tool response such as `accepted: true` establishes neither a rendered card nor
an answer. Silence, an empty response, a preselected recommendation, or elapsed
time is not a selection. Continue independent discovery while waiting; do not run
dependent actions until required input arrives.

For required asynchronous input, keep the turn active with interruptible waits of
at most 60 seconds and no answer deadline. Do not finalize saying a card is pending:
ending the turn can remove it. A request to stop or debug the workflow takes priority.

When desktop screen controls are available, verify the actual card and the
preceding Resources list using [desktop prompt verification and recovery](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico/references/desktop-prompts.md).
Use that reference also if a card collapses or is reported missing. Keep API
acceptance, observed UI rendering, and answer delivery as separate evidence.
Respect deliberate dismissal and cancellation. Cancellation ends the workflow;
a stale answer does not restart creation without a new instruction.

## Choose settings, then execute

Ask only for choices discovery cannot resolve. Do not ask beginners to choose
Site/Tenant/Both when their requested outcome already decides.
For connection setup, present discovered endpoints with a proposed name and default
selection. For resource creation, explain placement, capacity, networking, and boot
effects as they become relevant. Explain verified simulator limits: it cannot run
a real OS or support SSH merely because the Instance becomes Ready.

Derive coherent names from a user-supplied prefix. Propose a test address range or
boot configuration only after checking the actual environment and explaining any
unverified constraints. Never invent production network ranges or use sample secrets.

Before mutation, assemble the concrete action: target, resources to create/reuse,
selected settings, and practical effect. Collect any remaining settings through a
card. If execution is not yet authorized, present that completed action with a
resource-specific choice such as “Create this IP Block.” Once selected settings and
execution are authorized, proceed without asking at every API call. Prompt again
only for new required information or a material change.
