---
name: dsx-demo
description: Show the DSX demo question picker or launch the existing guided NICo onboarding flow. Use for a demo menu, docent question selection, or a booth walkthrough; answer ordinary product questions with the relevant DSX skill.
---

<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# DSX demo

When answering any catalog question, **run `scripts/nico_read.py` against the
selected operational deployment in this turn, report the requested live state,
and use the returned state**. Run the additional product readers for
LaunchLayer/VMaaS state. Apply this to all ten questions using the shared
[live inspection contract](../nico/references/response-presentation.md#complete-requested-live-inspection).
Rendering the picker itself requires no live reads. The REST button submits the
same question with an added request for the commands used to answer it.

Offer the question catalog and guided onboarding in one in-conversation picker.
For a direct request to start or resume onboarding, read and follow
[nico-onboarding](../nico-onboarding/SKILL.md) immediately, preserving its ordered
steps, run journal, selected scope, and authorization. Do not interpose a menu.
A bare `nico-onboarding` invocation still starts its existing guide at Step 1.
For undo, rollback, or reset of a saved demo, follow
[nico-onboarding-undo](../nico-onboarding-undo/SKILL.md). The picker opens a live
list of allocated tenant instances to choose one for release; opening it does not
authorize deletion or require an onboarding journal.

## Show the picker

The picker is complete only when it is visibly rendered inline in the current
conversation. Generating, finding, or validating an HTML file is not completion,
and a file left by an earlier run does not mean the current request was answered.
For every request to show the picker, follow exactly this path in the same turn:

1. Run `../../scripts/dsx_demo.py --output /absolute/task-owned/dsx-demo-picker.html`.
   Use the filename `dsx-demo-picker.html` exactly; Codex rejects underscores in
   inline visualization filenames.
2. Return the helper's complete `::codex-inline-vis{path="/absolute/path/dsx-demo-picker.html"}`
   directive as the final response, on its own line outside a code block.
   Keep this ASCII directive unchanged; it is Codex's inline rendering instruction.
   This step is mandatory even if the output file already existed or the task was
   resumed after context compaction.
3. Stop immediately after emitting that reference. Do not read the generated
   HTML, open it as a file, call a file-opening tool, paste its HTML source, or
   replace the visualization reference with a path, Markdown link, status report,
   or description of the picker.

The visualization reference is what renders the picker **inline in this Codex
conversation**. Never say that the picker is opening in a side or right panel.
Never claim that the picker was already launched unless the current response
contains the visualization reference. Keep any accompanying final prose to one
short sentence. A successful helper run supplies everything needed; return its
reference without inspecting the HTML.

Pass explicit or already selected connection/site settings using the shared
[connection contract](../nico/references/connections.md). The renderer reads saved
connection names locally and selects the explicit target, saved default, or sole
connection. Its always-visible top selector lets the docent change connections;
if selection is ambiguous, it requires a choice before sending. With no saved
connections, it shows that state and points to `nico-connect`. Rendering needs no
service access or credentials. Do not establish or repair connections to show it.

Use the installed plugin's `scripts/dsx_demo.py` to render the bundled
[question catalog](assets/questions.json) through [the template](assets/picker.html).
Resolve the helper relative to this skill: `../../scripts/dsx_demo.py`.
Run it with `--output` set to an absolute, writable, task-owned `.html` path
outside the installed cache. Prefer the task's visualization directory when
provided; otherwise use an authorized task output directory. Pass `--connection`
and optional `--site` only for the user's selected scope. Use `--view onboarding`
only when the user asks to see onboarding choices rather than start the guide.

Use the host's visualization guidance when available. Do not require another
plugin, network server, or source checkout to load the catalog or render the menu.
Only when the helper fails or the host explicitly reports that it cannot render
visualization references, offer a numbered list from `--list`. Do not infer that
inline rendering failed merely because the model cannot preview the HTML itself.
If the host's message bridge is absent, the picker exposes the full request for copying.

## Selection behavior

Selecting a question previews its exact text. **Ask this question** calls the
host's `window.openai.sendFollowUpMessage` with the full request, including
connection/site scope, the relevant product skill names, and a read-only boundary
for that question. The catalog question itself remains unchanged. Codex may show
its own confirmation. It sends to the current conversation; do not claim it fills
an unsent draft or creates a new task. Never automatically submit a question merely
because the picker was opened or a selection changed.
Changing connections updates all requests locally without changing the saved
default. A site filter applies only to its original connection; other connections
start with connection-wide scope. The selector remains visible in both demo paths.

On submission, first read the installed `SKILL.md` paths included in the request.
A skill name in visualization text does not prove its instructions were loaded.
Then use the relevant NICo, RMS, LaunchLayer, or VMaaS skill and shared
[presentation guidance](../nico/references/response-presentation.md). Do not read
evaluation reports, rubrics, or expected answers to answer a demo question. The
catalog is the single source for prompts and follow-ups; preserve their wording.
Use prepared access and explain failed reads without setup or repair.

Every catalog question's inspection clause is required live work. A documentation-only
explanation or instructions for running queries leave the question incomplete.
Report actual failures or missing connection/service configuration explicitly.

Each question has one **Show me the REST API calls** button. Clicking it sends
the original question followed by a request for REST commands through the same
host confirmation flow. Answer the question, including its requested live reads,
and show the commands in that response; no prior answer is required. Give one
simple Bash/curl code block with short comments covering the actual REST requests,
including filters and pagination. Placeholder base URLs and a token are sufficient;
omit authentication setup, credential retrieval, helper scripts, and retries.
Do not run the example commands separately. Identify
documentation-only steps without inventing REST endpoints. Keep failed calls distinguishable from successful
ones. This explicit request for curl examples overrides the normal prose-only
presentation default; it does not request provisioning commands for the whole workflow.

Start/resume buttons request `nico-onboarding`; Undo onboarding requests
`nico-onboarding-undo` and lists allocated tenant instances for a selected release.
It preserves the foundation for another launch. Selecting these entry points does
not grant blanket provisioning or deletion permission. Preserve the user's existing
authorization and ask for genuinely missing choices through that workflow.
Question-specific read-only constraints apply to the question; onboarding retains
its own authorization checks and the user's broader session constraints.

## Developer evaluation

The plugin owns the CLI question suite at `evals/benchmark.py` and its
[evaluation guide](../../evals/README.md). It consumes the same catalog and prompt
builder. Evaluation reports are developer evidence, not demo answers. Helper tests,
agent evaluations, and observed desktop interactions establish different things;
verify the actual host before claiming the buttons work there.
