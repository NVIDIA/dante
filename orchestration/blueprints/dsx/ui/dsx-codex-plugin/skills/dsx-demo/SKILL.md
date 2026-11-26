---
name: dsx-demo
description: Show the prepared DSX demo question picker. Use for a demo menu or docent question selection; answer ordinary product questions with the relevant DSX skill.
---

<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# DSX demo

Show the prepared ten-question picker inline. The demo launcher creates the HTML
and saved connection choices before the conversation starts.

## Show the picker

Return the exact `::codex-inline-vis{path="..."}` line from the workspace's
**Prepared DSX demo** instructions as the entire final response, outside a code
block. Stop there. Opening the picker needs no tool call: do not look up
connections, generate or copy HTML, read files, inspect services, or open a panel.
The reference renders the existing page in this conversation.

If no prepared reference was supplied in workspace instructions, tell the user
to open the demo with `bash launch-codex.sh` from their installer directory and
use `$dsx-demo` in that workspace. Do not search for or generate a page during
this request. Custom model instances can enable the same preparation with the
launcher’s `--dsx-demo` option; see [desktop setup](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/docs/codex-desktop.md).

## Selection and answers

The picker preserves all ten [benchmark questions](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/dsx-demo/assets/questions.json).
Choosing a question previews it; **Ask this question** sends its full request to
the current conversation through the host confirmation flow. Never submit a
question automatically when opening the picker or changing a selection.

The **Active connection** selector uses the saved choices prepared at launch.
Changing it scopes the next question without changing the saved default. A site
filter stays with its original connection. Relaunch to refresh saved choices.
No credentials or connection profiles are embedded in the page.

A submitted question includes the installed product skill paths and its focused
inspection command. Read those skills and run the requested live inspection
before answering. Follow the shared
[presentation guidance](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico/references/response-presentation.md): workflow
bullets with public documentation first, minimal live data last. Use prepared
access; failed reads do not authorize setup or repair. Do not consult evaluation
reports, rubrics, or expected answers.
