---
name: demo-recording
description: Record a desktop video of the DSX Codex plugin and NICo guided onboarding, operating the keyboard and mouse as a human would and answering every prompt. Use for this project's demo recordings, not for changing the plugin's onboarding behavior.
---

<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# DSX Codex Plugin Demo

This is a project-local recording skill. It directs the agent making the video;
it is not registered as a plugin skill or a new onboarding mode.

## What the recording must show

Make a real screen recording of Codex using the installed NICo onboarding skill,
with Chrome showing the matching resources in nico-ui. The agent plays the human
participant: read each question card, choose a sensible answer, and enter or select
it using the actual keyboard and mouse controls. Show all thirteen steps in order,
including Steps 1–5 before Step 6. Show reuse when it matches the user's scope.
When the user explicitly requires resetting and repeating the foundations, repeat
the applicable actions: create the provider IP pool, declare the Expected Machine,
and invite and accept the Tenant Account. Inspecting old completed resources does
not demonstrate those actions again. Verify the registered Site in Step 1 and
Machine discovery in Step 4 anew; explain that these are controller-owned state,
not resources the onboarding agent recreates.

Codex presents the onboarding sequence; nico-ui is the resource inspection
companion. Never show nico-ui's web Guided onboarding page during the recording,
including behind an open drawer. Its independent progress indicator is unrelated
to the Codex interaction and confuses the story. The web flow remains the source
for the plugin's step order; that does not make it part of the demo's browser UI.

“Sane defaults” means the answers the recording agent supplies to those prompts.
It does not mean skipping cards, pre-answering the whole guide in the initial
prompt, or changing the plugin to choose settings without asking. Do not shorten
the walkthrough into an instance-only demo.

## Prepare the recording

- Confirm the selected local deployment, site, Codex plugin, and nico-ui session.
  Discover current settings rather than copying an old URL, UUID, or screen
  coordinate. Keep environment checks and capture setup outside the main take.
- Rehearse the browser navigation outside capture. Start on an ordinary resource
  page relevant to Step 1, with the correct site selected. Close onboarding views,
  old result drawers, and stale demo-player tabs before framing the take.
- Prepare a readable screen layout showing Codex and nico-ui. Check text size,
  cursor visibility, capture dimensions, and a short test recording before the run.
  Avoid covering the question cards or the resource results with overlays.
- Use the user's authorized demo scope. A request to record alone does not
  authorize deleting infrastructure. If the user explicitly asks to reset previous
  onboarding resources, perform that cleanup before capture: identify the demo
  runs and exact object IDs from their journals, verify ownership and dependencies,
  and delete in reverse dependency order. Release demo associations as needed and
  verify deletion, capacity release, and the remaining baseline. Preserve shared
  sites, discovered hardware, tenant accounts, and other pre-existing resources
  unless broader deletion is explicitly authorized. Never delete by name prefix
  alone or hide unresolved cleanup by skipping steps.
- Before an authorized foundation reset, verify dependencies and retain the exact
  inputs needed to recreate each resource, including recoverable credential-source
  references where required. Keep protected restoration inputs outside the repo,
  plugin cache, recording, and nonsecret journals. Establish that restoration is
  possible before deletion; missing required inputs block that reset, not justify
  substituting an old resource inspection for the requested repeated action.
- Plan one chronological story and the requested duration before recording.
  Allocate visible time to Steps 1–5, browser navigation, readable choices, and the
  final result. Keep administrative preparation and repeated checks out of the
  main story; a booth demo should not spend most of its time on tool activity.
- Use a dedicated output directory outside the repository for raw video, the
  finished video, and editing notes. This skill does not place recordings in the
  plugin bundle.

## Act as the person using the plugin

1. Start capture before invoking the installed onboarding skill in Codex. Give it
   a normal guided-onboarding request, leaving its choices to the question cards.
   Keep the instruction to operate the recording separate from the onboarding
   request so it does not turn into an instruction to bypass prompts.
2. Follow all thirteen numbered steps and the optional-fabric decision in order.
   Let the skill present each step and each needed question. Show reuse or an
   inapplicable step explicitly when appropriate; do not silently skip it. Give
   each step its own visible Codex explanation and corresponding resource view or
   verification. A caption listing Steps 1–5 over footage of Step 6 does not count.
3. Inspect the actual rendered card. Read the question and available choices,
   then use keyboard and mouse input to select or type a sensible answer and
   submit it, just as a person would. Leave it visible long enough to read.
   Verify that the submitted answer reaches the conversation before proceeding.
4. Base answers on the actual environment and the question's meaning. A proposed
   name, address range, capacity, or networking choice is an answer to that card,
   not a universal default. Do not invent missing credentials or deployment facts.
   Do not ask the user to answer ordinary demo choices they delegated to the agent.
5. Let the plugin perform its normal actions and checks. Use screen controls for
   the participant's interactions with Codex and Chrome; do not replace them with
   DOM automation, injected replies, or direct API writes to produce the footage.
   The plugin may use its normal API and tool workflow behind the conversation.
6. Demonstrate how to find each resource in nico-ui: move to the relevant sidebar
   item, click it, let the list settle, and deliberately select the matching row
   to open its details. Use visible search or filters when useful. During the
   take, do not jump to resources by pasting deep links into the address bar or
   using route scripts. Do not stack clicks while pages are changing. Viewers
   should be able to follow the path and connect the resource's name, settings,
   and actual state to the preceding answer in Codex.
7. Continue through the final instance result. Keep Pending, Ready, and confirmed
   OS boot distinct. If the deployment uses simulated hardware, describe that
   plainly and do not claim an OS or workload ran.

Do not fabricate question cards or answers, silently bypass a broken prompt, or
stage resource screens. If a card collapses, reopen the same card and answer it.
If the flow fails, preserve the take and report the actual problem; resolve it
before claiming a complete demonstration. Do not modify the plugin just to make
the recording appear successful.

## Browser pacing

Move the cursor toward the intended control before clicking and allow a short
pause so the viewer can locate it. After a navigation click, wait for a settled
list before selecting a row. Hold the opened resource long enough to read its
name and the fields that matter, typically at least 4–6 seconds; allow longer for
question cards or dense details. Use a few controlled scrolls rather than rapid
jumps. Keep deliberate navigation and reading time at normal speed in the edit.
Waiting for the UI to load and allowing the audience to read are different needs.

## Title, captions, and editing

Use the exact title **DSX Codex Plugin Demo**.

Use simple, direct language throughout. Captions should identify the actual step,
action, or state, such as “Choose an IP range,” “Create the VPC,” or “Instance
Ready.” No marketing slogans, dramatic taglines, or abstract claims. Do not use
“From intent to infrastructure,” “An instance, with evidence,” or similar wording.

Keep Codex explanations concise and put documentation and nico-ui links in a
deduplicated **Resources** list at the bottom of the response. Keep the normal
question cards visible and the conversation understandable.

Preserve every step, question, entered answer, and submission in the full demo.
Trim setup mistakes or shorten idle waits only without hiding decisions or
misrepresenting elapsed time. Label sped-up or omitted waits plainly. Retain the
raw capture and source intervals for any edited version.

When the user requests highlights or a short booth cut, carry that format forward
into revisions. Cut idle waits, repeated narration, redundant result views, and
tool overhead first. Preserve all thirteen numbered steps in chronological order,
with actual footage of each choice or reuse decision and its resource connection.
Include the navigation clicks that explain how the browser reached the resource.
Do not jump from the introduction to Step 6, rush every page to meet an arbitrary
runtime, or use chapter captions as substitutes for missing footage. Keep the full
capture available alongside the short cut.

## Verify and deliver

Use a new versioned directory and video filename for each revision. Point its
player at that exact file and initialize playback at time zero rather than
restoring an old seek position. Preserve earlier takes without reusing their
delivery links for new contents.

Build a step index containing each of Steps 1–13, its source interval, its final
timestamp, and the visible action or resource. Review actual rendered frames at
every indexed timestamp and the transition from Step 5 to Step 6. Check that the
opening shows Step 1, all later steps follow in order, question answers are
readable, browser routes are understandable, and no web onboarding screen appears.
Captions, a chapter file, or a successful render alone do not prove these points.

Open the exact delivered player in Chrome and verify playback from zero, chapter
jumps, and the ending. Check that each claimed result matches the displayed
resource state. Deliver the playable video and its local path, with duration and
any material limitation stated simply. Do not call a partial run complete. Keep
supporting resource links in the final Resources list.
