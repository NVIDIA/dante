<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Edit, reload, and test the plugin

The plugin root is `src/dsx/dsx-codex-plugin` within DANTE. Edit this directory,
including skill directories, `SKILL.md`, references, agent metadata, scripts, and
the manifest. The personal marketplace's source must resolve to this plugin
directory, not the DANTE repository root. An installed plugin is a versioned copy:
editing the source alone does not update that copy or the desktop's skill catalog.

## During development

From the plugin root, run:

```sh
python3 scripts/plugin_dev.py reload
```

The command validates the plugin and skills, confirms the marketplace source,
updates the version using the installed plugin-creator cachebuster helper, runs
`codex plugin add`, and compares the installed files with this checkout. It checks
the complete file set, so removed or renamed skills cannot silently remain in the
installed bundle. It installs edits inside the plugin directory, including
uncommitted edits; it does not package other DANTE components or stage or commit files.

The development agent must then refresh the **running desktop app** itself using
screen controls. This is part of the authorized reload workflow, not a routine
handoff to the user:

1. Open **Plugins** in the sidebar.
2. Click the **Manage gear** in the upper-right corner.
3. While on that management page, press **Ctrl+K**, search for `reload`, and run
   **Force reload skills**.
4. Return to the task and inspect the `$nico` picker without submitting a message.
   Preserve the user's draft and remove only the test input afterward.
5. Test newly loaded instructions in a **new Codex task** when the user requests
   that task. Keep this separate from the completed UI refresh and picker check;
   earlier task instructions remain in context.

The Manage step is required in the desktop build tested here. The command was
absent from both the task screen and the Plugins browse page; opening Manage made
it visible. This route was checked in the actual running UI, not inferred from a
command definition in the application bundle.

The current names are `nico`, `nico-connect`, `nico-cli`, `nico-health`, and
`nico-onboarding`. After a rename, check both that the new name appears and that
the removed name disappears. Ask the new task to report its available NICo skill
names and `SKILL.md` paths without reading the source or inferring the names.
Those paths must use the version printed by the reload command. If no new task has
been requested, report the context-path check as unperformed rather than describing
the desktop refresh itself as pending.

**Force reload skills** refreshes the live desktop catalog through
`skills/list` with `forceReload: true`. This was tested against the bundled
app-server version 0.153.4: it picked up a renamed skill, a changed description,
and new version paths after a separate CLI reinstall. Report the actual picker
and task result separately from the command's installed-file verification. The
Plugins browse page's circular-arrow Refresh button is not equivalent: its
handler invalidates frontend queries without explicitly forcing the backend skill
catalog to reload.

For the reported stale installation, uninstalling through the desktop app and
clicking **Install plugin** on NICo's plugin details page also restored discovery.
The actual `$nico` picker then showed **NICo, CLI, Health, Connect, Onboarding**.
Use the Manage-page reload for normal development; a desktop reinstall is a
recovery path, and still needs the picker check.

To inspect the installation without changing its version or files:

```sh
python3 scripts/plugin_dev.py check
```

The helper uses the system skills under `$CODEX_HOME/skills/.system`, or
`~/.codex/skills/.system` by default. Use its `--help` for overrides when those
helpers or the marketplace live elsewhere. It uses the supported Codex commands;
it does not edit the marketplace or Codex configuration by hand.

## Agent-operated desktop refresh

Use the available desktop tool when one is exposed. Otherwise inspect the local
display and installed capture/input capabilities before concluding that screen
control is unavailable. On the Linux X11 desktop verified on 2026-09-16, the agent
used the existing `DISPLAY` and `XAUTHORITY`, Python Pillow's
`ImageGrab.grab(xdisplay=os.environ["DISPLAY"])` for screenshots, and Python
`ctypes` with `libX11.so.6` and `libXtst.so.6` for mouse and keyboard input.
No dedicated computer-control tool or application restart was required.

For this fallback, open the existing display with `XOpenDisplay`; declare the
`ctypes` argument/return types before passing display pointers. Use
`XTestFakeMotionEvent` and paired `XTestFakeButtonEvent` calls for clicks. Resolve
keys with `XStringToKeysym`/`XKeysymToKeycode`, send paired `XTestFakeKeyEvent` calls,
release modifiers, and flush with `XFlush`. Capture and inspect the screen after
each navigation step. Use the screenshot's actual pixel dimensions: the image
viewer may resize it. Keep temporary control helpers and screenshots outside the
repository; saved coordinates are not a reusable UI contract.

Navigate the route above from the observed UI, verify **Force reload skills** is
actually in the command palette, then select it. Check the picker afterward; a
closed palette alone does not establish that the catalog refreshed. On the tested
build, the command returned to Manage without a success toast, and the subsequent
`$nico` picker displayed **NICo, CLI, Health, Connect, Onboarding**. Selecting a
skill and clicking its composer chip opened its `SKILL.md` preview without sending
a message. Restore the prior task and draft after inspection. Do not submit test
input, invoke onboarding, or create a separate task as a side effect of refreshing.

Keep CLI bundle checks, observed command execution, picker/preview results, and
fresh-task context paths distinct in the report. If screen access fails, describe
the specific failure and leave only the affected check pending; do not routinely
ask the user to execute the refresh for the agent.

## Refresh native MCP in the running desktop

Native MCP registration is separate from skill discovery. After the registration
helper writes Codex configuration, inspect the current task's tool catalog. If
the server is absent, refresh the actual running backend; starting another CLI
app-server verifies that separate process only.

On the tested desktop build (bundled Codex 0.153.4), open **Plugins → Manage**,
observe the NICo plugin's current enabled state, then disable and re-enable that
plugin. This is a local configuration refresh; restore the enabled state before
continuing. Inspect each screen rather than replaying coordinates. The plugin
toggle reloads runtime configuration in existing tasks; the MCP server's own
toggle does not perform the same reload. **Force reload skills** remains the
separate skill-catalog refresh described above.

In the September 17 test, all 35 native NICo tools appeared during the existing
task after this refresh. A native `nico_get_all_site` call then returned the
Registered `nico-microk8s-site`, matching the earlier REST/MCP target checks.
No new task or submitted user message was needed. Always verify actual tool
availability and a call; UI toggle success alone is insufficient evidence.

## Test the guided onboarding interaction

Skill invocations in this project are development tests. Reproduce a reported
failure, fix the plugin, then run the validation and commit/reinstall cycle below.
Compare onboarding only against **Guided onboarding** in Dante's
`src/dsx/nico-ui/app.js`: the ordered cards in `renderOnboarding` and their linked
forms and completion checks. The skill's [step guide](../skills/nico-onboarding/references/steps.md)
maps that source to thirteen numbered steps and each step's official documentation.

In a fresh task with the updated skill, test a bare onboarding invocation. It must
start with the registered Site, include its official guide/API and nico-ui links
in the response's Resources footer, verify the selected site, and advance to the
first incomplete numbered step. With a selected
Registered site and no root IP Blocks, that is Step 2's network configuration;
an outcome/scenario menu or a final checklist is a failure. Test reuse, a pending
mutation, and boot confirmation with synthetic fixtures before any authorized
live provisioning. A test invocation alone does not authorize live mutations.

Test both branches of the [presentation contract](../skills/nico/references/response-presentation.md).
With a verified target, complete settings, and existing execution authorization,
the agent must state the concrete action and advance without a redundant choice or
approval card. With actual missing input or authorization, it must preserve that
boundary. Accepted writes retain exact IDs immediately; Pending, Ready, and OS boot
remain separate claims. Use the [behavioral scenarios](evaluations.md) to check
these decisions before any authorized live run.

For prompt tests, inspect the actual desktop: verify the concise current-step
explanation, its final Resources list, the plain-text card, and delivery of a
submitted answer back to the same active flow. The immediately preceding assistant
response must supply relevant official documentation and actual existing-object
links for the decision and its choices. Incidental dependency mentions do not
require repeating every dependency's documentation. The card must not repeat links.
Check that each destination appears once in the footer and none are scattered
through the response body. Links in local skill files or an unrelated earlier
response do not establish this user-facing context. Record footer rendering, card
rendering, and answer delivery separately until observed. `accepted: true` is only
request acceptance. Recheck usability while waiting: an initially visible card
can collapse during an active turn. The tested desktop automatically hides a new,
untouched question after 30 seconds; this is not an agent-set answer deadline.
Use the existing question's **Answer question** button to reopen it without that
deadline. On an open card, a pointer click on its inert **Question** heading or
question text also clears the deadline. Inspect the actual screen first and avoid
options, dismiss controls, **Skip**, and **Send**. Recovery does not authorize
choosing or submitting an answer; an explicit request for the agent to select demo
defaults is a separate scope of authorization.
Verify the same unanswered card stays visible beyond 30 seconds. Do not reissue
questions or abandon the flow merely because the automatic display timer elapsed.
Respect an explicit dismissal or cancellation. If the existing question cannot be
recovered through available controls, follow the shared prompt contract's bounded
tool retry and preserve the unanswered step when reporting an interaction blocker.

### Historical desktop interaction observations

The observations below record the instructions and desktop build used at the time.
They do not validate newly installed instructions. Historical linked questions are
not the current presentation contract: new questions use the preceding response's
Resources footer and a plain-text card.

On 2026-09-16 an initial Step 2 card was observed rendering, then collapsing after
about 30 seconds to “Answer question” buttons. The agent kept waiting for roughly
ten minutes until the user reported no visible prompt. A simplified retry rendered,
and the user's “Help me choose a test range” selection reached the same active flow.
This verifies retry rendering and answer delivery, not full onboarding, authorized
resource creation, or discovery of a newly installed skill version. Installed app
code also showed an untouched-card dismissal deadline cleared by user interaction.
The tool has no timeout parameter; the agent can clear this desktop deadline through
the ordinary pointer interaction or reopening described above.

A subsequent Step 2 prompt included Markdown links for the IP Block guide, its
Create API, and the selected Site. The user submitted “Use these test settings.”
Actual desktop inspection showed linked resource labels rendered in the
conversation's question, but only plain labels in the floating composer. The
tested renderer converted the composer's Markdown to text and dropped destinations;
the question transcript retained Markdown. That observation motivated keeping
resource links in the assistant response's Resources footer. It did not establish
clickable-link support in the floating composer, and plugin instructions cannot
change the desktop renderer.

Record instruction evaluation, UI interaction, full resource execution, and fresh
desktop skill discovery separately. Passing one does not establish the others.

A fresh September 16 walkthrough loaded
`0.1.0+codex.20260916223141`, reused the saved Registered/online Site, and resumed
Step 2 with the prior test settings. The linked question rendered, and the user's
explicit **Create this IP Block** answer authorized that operation. The deployed
schema and local network overlap checks passed; POST returned 201, and canonical
detail confirmed Ready with the requested name, prefix, routing, Site, and provider
ownership. This verifies Step 2 execution, not completion of onboarding.

At Step 3, both the original host-selection card and its simplified recovery card
rendered and then disappeared without a submitted answer. The flow paused without
selecting hardware or performing further writes. The created block and resume point
were retained in an owner-readable record outside the repository. This reproduces
the desktop card-lifetime limitation despite the successful Step 2 interaction;
reissuing a card restarts the display timer and does not solve that limitation.
After the user asked to remove the timer, the agent reopened the existing Step 3
question through **Answer question**. It remained visibly open and unanswered for
49 seconds, exceeding the automatic deadline. Installed app code confirmed that
reopening sets the question's deadline to null; clicking inert content inside an
open card invokes the same deadline-clearing interaction. This verifies recovery
without an answer or a new tool request. The user subsequently answered that same
host-selection question. Later cards also stayed open beyond 30 seconds; the final
launch card was observed still unanswered after approximately eight minutes and
subsequently delivered the user's launch choice without a replacement prompt.

The same walkthrough verified Steps 1–12. It reused the selected Site, Expected
Machine, discovered Machine, and Ready Tenant Account. Explicitly approved writes
created the root block, Instance Type and machine association, Registered compute
and network allocations, Ready derived tenant block, FNN VPC, VPC Prefix, and
simulator-only OS definition. Optional InfiniBand and NVLink steps were skipped
based on verified hardware and Site capabilities. The chosen protected iPXE source
uses the upstream simulation test's no-boot behavior, with phone-home and user-data
overrides disabled. This run cannot establish real OS boot or SSH access.

Step 13 creation returned 201, and canonical detail confirmed the selected host,
tenant, Instance Type, VPC, VPC Prefix, and OS references. The instance advanced
from Pending to Provisioning after the controller's inventory receipt guard.
It did not reach Ready within the bounded check. Read-only Core diagnostics found
`FNN VPC found but no FNN config found`: the live configuration lacked its FNN
section, and the VPC had no routing profile despite the Site advertising native
networking support. The simulator retried network-config retrieval before sending
observations, causing a primary-DPU heartbeat timeout and leaving the host at
`Assigned/WaitingForNetworkConfig`. Restarting that DPU would not fix the missing
configuration. Accepted resources were retained; site configuration or replacement
tenant networking needs a separately scoped recovery. Step 13 was incomplete at
the end of that walkthrough; the later rehearsal below is a separate observation.
Fresh-task instruction-path discovery after the local reload is also unperformed
and remains separate from the observed desktop picker refresh.

## September 17 helper and simulator validation

The workflow/evidence update passed 118 standard-library tests, including a local
HTTP plan/apply/resume cycle, concurrent registry updates and workflow attempts,
ambiguous-write reconciliation, pagination drift, and scoped readiness checks.
Plugin and skill validation and local Markdown links were checked separately.

An independent agent evaluated two exported synthetic tasks. Its boot-pending
trace passed directly. Its partial-inventory answer correctly retained uncertainty
and diagnosed the supplied 403, but the raw trace omitted the checker's exact
`coverage` field. That raw artifact was preserved; a separate normalization added
the field supported by the original answer and passed. This checks two decisions,
not all scenarios or fresh desktop skill loading. See [evaluation rules](evaluations.md).

Read-only live snapshots, diagnosis, and preflight succeeded against the selected
local MicroK8s deployment. After the user explicitly authorized a simulator
rehearsal, the agent associated one available Machine with an existing Instance
Type, created a one-unit compute Allocation, and launched `codex-booth-rehearsal`
using existing tenant networking and a simulator OS. The Allocation reached
Registered and the Instance reached Ready, first observed 5 minutes 16 seconds
after acceptance. Canonical read-back verified the selected identities, all eight
recorded resource gates passed on read-only resume, and the before/after report
showed the association, Allocation, and Instance changes. Accepted IDs and local
artifacts were retained outside the plugin under the operator's NICo state
directory; the resources remain available for inspection.

The preflight correctly remained pending for a current scoped observation of the
Core FNN configuration: REST advertised FNN, but direct access to the running
Core configuration was unavailable to this user. This is missing evidence, not
a finding that the current configuration is broken. Simulated readiness and a
phone-home-disabled OS do not establish physical OS boot or SSH access. This
rehearsal reused prerequisites; it did not repeat all thirteen onboarding steps.

The actual question transcript rendered its official resource links and the
submitted authorization returned to the active task. The floating question card
was not observed before the answer arrived, so this run does not revalidate its
rendering or lifetime behavior. Desktop refresh/picker observations and fresh-task
instruction loading must still be reported separately for each installation.

## September 17 native MCP connection validation

This records the original direct HTTP registration. It is superseded by the stdio
adapter described in [architecture](architecture.md). Upgrading an existing
installation requires re-running `scripts/nico_codex_mcp.py register` for each
plugin-managed connection, followed by the native MCP desktop refresh above.
The adapter renews credentials per operation, pins routing, redacts responses,
and exposes pagination to the agent. The original header-helper tests below did
not establish recovery from a backend REST 401 wrapped in an HTTP 200 MCP result.

The connection flow discovered the existing `nico-rest/nico-mcp` Deployment and
its `nico-mcp-nodeport` Service in MicroK8s. One ready backend served
`http://127.0.0.1:30080/mcp`. Allowlisted deployment arguments pinned the same REST
service, organization, and API segment as the saved `local-microk8s` connection.
Authenticated MCP metadata and the first site page matched canonical REST reads.
Safe deployment identity and verification evidence were saved outside the plugin.

The native registration helper installed a private, content-addressed authentication
runtime outside the checkout/cache and configured `nico-local-microk8s` through
Codex's structured configuration API. It used renewable Kubernetes client
credentials and enabled 35 observational tools. Repeated registration preserved
the existing entry. A fresh, task-free Codex app-server discovered all 35 tools,
and the running desktop's MCP settings showed the server enabled. The subsequent
desktop runtime refresh exposed all 35 tools in the existing task, and its native
site inventory call passed. Safe evidence was saved in the connection registry.
The 144-test suite, plugin validation, and all five skill validations passed.
Helper renewal was tested with changing credentials; a live token-expiry cycle
was not exercised.

Regression coverage includes target mismatch, malformed upstream results,
credential-source failures without secret output, preserved unrelated settings,
registration ownership, interrupted runtime installation, and recovery after a
configuration write whose final verification was interrupted. Endpoint discovery
remains agent-guided; snapshot and workflow helpers retain their REST backend.

## September 17 audit regression validation

Regression tests cover the follow-up audit's script failures: secret-bearing
MCP results, credentials expiring during a persistent session, server-default
organization mismatch, incomplete ownership and secondary VPC checks, historical
boot events after a reboot, degraded comparison coverage, and onboarding prerequisite
order. Skill descriptions, routing, and UI metadata were separately reviewed to
distinguish plugin connections from CLI profiles.

The adapter's portable tests use a persistent stdio subprocess and a local fake
MCP endpoint. A separate integration check used the actual upstream `nico-mcp`
binary at `b8625464` with a fake REST endpoint. It discovered all 35 tools, pinned
the selected organization despite a different server default, removed secret
canaries, exposed coverage, acquired changed credentials in the same process,
and recovered on the next call after a backend 401. No live credentials or
infrastructure mutations were needed for these failure cases.

The saved `local-microk8s` registration was migrated to the adapter. After the
running desktop's plugin toggle refresh, a native site read in the existing task
returned `test-org` and a second content block containing pagination and complete
coverage. This verifies the running native path; it does not establish a live
token-expiry cycle, physical boot, or newly loaded skill behavior in a fresh task.
Observer failure cases use synthetic fixtures, with separate positive cases for
valid current boots, provider-owned operating systems, and supported VPC selectors.

## Before and after a commit

Follow DANTE's root `AGENTS.md` for its required commit validation. The commands
below run from the plugin root and apply when refreshing a local installation.
For source-only work, run `just dsx-codex-plugin-test` from the DANTE root and
validate the manifest and skills without registering or changing a marketplace.

Prepare the cachebuster before committing so the installed version is part of the
same commit as the plugin content:

```sh
python3 scripts/plugin_dev.py prepare
python3 -m unittest discover -s tests -v
git diff --check
```

Review the diff, explicitly stage the completed files and
`.codex-plugin/plugin.json`, and commit with a descriptive message after the
required DANTE validation passes. Immediately
after that commit, run:

```sh
python3 scripts/plugin_dev.py reload --no-bump
git status --short
```

`--no-bump` validates and reinstalls the prepared version without making another
manifest edit. Finish with the desktop refresh and new-task test above. Record
the commit, validation result, installed version, desktop discovery result, and
any remaining uncommitted work. Do not describe a fresh CLI subprocess as a test
of the desktop picker.

## Renaming a skill

Rename its directory and YAML `name` together. Update its
`agents/openai.yaml` display name and default prompt, links from other skills,
README examples, and any tests or references using the previous path. Keep
connection setup (`nico-connect`) separate from infrastructure creation
(`nico-onboarding`). Run the same reload workflow for edits, additions, removals,
and renames; do not copy files into an old cache directory.

## Why restarting did not resolve the September 16 issue

The source and CLI installation were at `0.1.0+codex.20260916205356`, while a new
desktop task still advertised `0.1.0+codex.20260916191734` and the old skill names.
The older cache directory no longer existed. The running desktop app-server
process had started before the rename and used a different binary from the CLI.
The prior fresh-CLI discovery test established only that the on-disk install was
current; it did not test that desktop process's catalog.

An isolated reproduction used a temporary Codex home and a long-running copy of
the same bundled app-server. After warming its skill catalog, a separate CLI
installed a new fixture version with a renamed skill and an updated description.
Ordinary `skills/list` still returned the old name, description, and deleted cache
paths. `skills/list` with `forceReload: true` returned the new names, content
metadata, and version paths. No model call or NICo access was needed for this test.

The initial diagnosis verified the backend API but incorrectly treated a command
registered in the app's code as available from every screen. In this desktop
build its handler is mounted on the Plugins management page; commands without
mounted handlers are hidden. The corrected path and the updated picker were
verified on screen on 2026-09-16 after a desktop uninstall/reinstall. No full-app
restart was needed.

Use that refresh and verify the picker instead of assuming that reinstalling or
reopening the app refreshed the backend. The public [local plugin installation guidance](https://developers.openai.com/plugins/build/plugins#install-a-local-plugin-manually)
describes marketplace source paths and restarting after changes; the live refresh
step addresses the stale desktop catalog observed here.
