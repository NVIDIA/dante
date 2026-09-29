---
name: dsx-demo
description: Show the DSX demo question picker or launch the existing guided NICo onboarding flow. Use for a demo menu, docent question selection, or a booth walkthrough; answer ordinary product questions with the relevant DSX skill.
---

<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# DSX demo

Offer the question catalog and guided onboarding in one in-conversation picker.
For a direct request to start or resume onboarding, read and follow
[nico-onboarding](../nico-onboarding/SKILL.md) immediately, preserving its ordered
steps, run journal, selected scope, and authorization. Do not interpose a menu.
A bare `nico-onboarding` invocation still starts its existing guide at Step 1.

## Show the picker

Resolve explicit or already selected connection/site settings using the shared
[connection contract](../nico/references/connections.md). Rendering the menu
requires no service access or credentials. If no target is selected, render with
conversation settings; resolve any ambiguity when a question is actually asked.
Do not establish or repair connections just to show the menu.

Use the installed plugin's `scripts/dsx_demo.py` to render the bundled
[question catalog](assets/questions.json) through [the template](assets/picker.html).
Resolve the helper relative to this skill: `../../scripts/dsx_demo.py`.
Run it with `--output` set to an absolute, writable, task-owned `.html` path
outside the installed cache. Prefer the task's visualization directory when
provided; otherwise use an authorized task output directory. Pass `--connection`
and optional `--site` only for the user's selected scope. Use `--view onboarding`
only when the user asks to see onboarding choices rather than start the guide.

Emit the helper's `visualize{"path":"/absolute/path.html","title":"DSX demo"}`
reference on its own line in the final response. Keep accompanying prose brief.
Use the host's visualization guidance when available. Do not require another
plugin, network server, or source checkout to load the catalog or render the menu.
If the host cannot render inline content, offer a numbered list from `--list`;
if its message bridge is absent, the picker exposes the full request for copying.

## Selection behavior

Selecting a question previews its exact text. **Ask this question** calls the
host's `window.openai.sendFollowUpMessage` with the full request, including
connection/site scope and a read-only boundary for that question. Codex may show
its own confirmation. It sends to the current conversation; do not claim it fills
an unsent draft or creates a new task. Never automatically submit a question merely
because the picker was opened or a selection changed.

On submission, use the relevant NICo, RMS, LaunchLayer, or VMaaS skill and shared
[presentation guidance](../nico/references/response-presentation.md). Do not read
evaluation reports, rubrics, or expected answers to answer a demo question. The
catalog is the single source for prompts and follow-ups; preserve their wording.
Use prepared access and explain failed reads without setup or repair. Follow-up
buttons refer to the answer in this same conversation; resolve unclear resource
references rather than guessing.

The onboarding buttons request the existing `nico-onboarding` workflow. Selecting
them does not grant blanket provisioning permission. Preserve the user's existing
authorization and ask for genuinely missing choices through that workflow.
Question-specific read-only constraints apply to the question; onboarding retains
its own authorization checks and the user's broader session constraints.

## Developer evaluation

The plugin owns the CLI question suite at `evals/benchmark.py` and its
[evaluation guide](../../evals/README.md). It consumes the same catalog and prompt
builder. Evaluation reports are developer evidence, not demo answers. Helper tests,
agent evaluations, and observed desktop interactions establish different things;
verify the actual host before claiming the buttons work there.
