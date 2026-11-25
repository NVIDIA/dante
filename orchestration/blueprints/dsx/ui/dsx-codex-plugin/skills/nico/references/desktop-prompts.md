<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Desktop prompt verification and recovery

Read this for actual desktop interaction checks or a missing/collapsed NICo prompt.
These observations describe the Codex desktop build tested on 2026-09-16; inspect
the current screen before applying a workaround. They are not NICo API requirements.

## Verify the interaction surface

When screen controls are available, confirm that the actual question and options
are visible and usable. An “Answer question” button or tool `accepted: true` result
alone does not prove that. Follow [response presentation](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico/references/response-presentation.md):
keep the card's question and choices plain text, and verify relevant documentation
and evidence links in the preceding assistant response's bottom Resources
list. The tested build strips links from its floating composer; do not duplicate
links there or claim its plain labels are clickable. Card usability and response
link rendering are separate checks.

When testing without screen access, record visual verification as pending. Do not
claim an interaction passed from tool acceptance alone. Actual answer delivery is
separate evidence from rendering and from successful NICo execution.

## Keep the same question usable

The tested build automatically collapses newly opened asynchronous cards after
30 seconds. Do not impose that timer as an answer deadline. Inspect the current
screen and any draft first, then click inert question text or the “Question” heading
inside the visible floating card to clear its timer. Mere focus did not clear it
in that build. If it already collapsed automatically, use its observed “Answer
question” control to reopen the same card and verify it remains usable.

Preserve drafts and the user's control of submission. Do not select, type, or submit
an answer on their behalf unless they explicitly authorized that interaction.
Authorization to choose verified defaults usually removes the need for a card;
do not manufacture prompts merely to answer them. Default authorization does not
supply missing required facts. Do not replay saved coordinates.
Respect deliberate user dismissal; the workaround applies only to automatic collapse.

If recovery is unavailable or fails, retry the prompt tool once with one simple
question for the same step and check the result. If no usable input surface can be
restored, report the interaction failure and pause dependent work, preserving the
step, question, draft, and prior choices for resumption. Do not infer an answer,
substitute an inline question, or create an endless series of replacement cards.

The development [screen-control procedure](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/docs/development.md#agent-operated-desktop-refresh)
describes available Linux controls; use it only when that environment matches.
