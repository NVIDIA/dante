<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Repository guidance

This directory packages the DSX Codex plugin within DANTE. The repository root
`AGENTS.md` governs repository-wide validation and Git operations. Read
`README.md` and `docs/architecture.md` before changing its behavior.

- `.codex-plugin/plugin.json` defines plugin metadata and skill discovery.
- `skills/` contains task instructions, agent metadata, and focused references.
- `scripts/` contains the Python connection manager and read-only REST/MCP client.
- `tests/` contains standard-library unit tests for the scripts.

Keep connection onboarding and read-only inspection separate from infrastructure
provisioning. Store credential-source references outside the repository and plugin
cache; never commit credentials or connection registries. Keep the README, skill
instructions, references, and manifest consistent when workflows change.

User-facing NICo responses explain workflows and results without CLI or curl
commands by default. Show commands only when the user explicitly requests them,
and provide only the requested interface(s). When requested, show complete raw
commands directly in the response. Never ask users to run or source a Bash file,
whether generated, in a checkout, or bundled with the plugin. Never make a local
helper outside the skill a prerequisite. Keep command templates in the skill's
references; agent-side utilities must not become hidden dependencies of the
commands shown to users.

## Development and testing contract

This directory is the development workspace for the DSX plugin and NICo skills.
Treat skill invocations here as development tests unless the user specifies
another purpose. Verify the requested flow end to end, reproduce failures, and
fix the plugin when it does not work. Complete validation and DANTE's commit
workflow for fixes; use the local reinstall workflow below when a local
installation is part of the task.

Verify user-visible behavior in the actual desktop UI when the test depends on
it. A tool returning `accepted: true` is not evidence that a prompt card rendered,
that the user answered, or that the flow passed. Keep API acceptance, installed
file checks, and observed UI behavior distinct; report unverified steps as
pending. Preserve the user's test scope and existing authorization: testing a
skill does not by itself authorize live infrastructure mutations.

For onboarding parity, use only Dante's **Guided onboarding** flow in
`src/dsx/nico-ui` (the sibling `../nico-ui` directory): `renderOnboarding`, the
forms it opens, and their completion checks. Match its numbered order and
per-step official documentation links. Do not substitute an outcome menu or
infer the flow from other NICo UI pages.

## Developer workflow

1. Inspect `git status --short` and the existing diff before editing. Preserve
   outstanding work and include it when the user asks to finish it.
2. Apply the `plugin-creator` skill for plugin development and its validation and
   local update workflow. Apply `skill-creator` when creating or updating skills.
   Resolve helper paths from the available skill's `SKILL.md`.
3. Make focused changes and add or update meaningful tests when script behavior
   changes. Keep local references valid when moving or renaming skills.
4. When updating a local installation, prepare the local refresh before committing
   using `plugin-creator`'s `references/installing-and-updating.md`: validate the
   marketplace and plugin names, confirm the marketplace points at this source,
   and run `update_plugin_cachebuster.py`. Include the manifest cachebuster in the
   same commit as the content changes so reinstalling leaves no extra version edit.
   Use the provided helpers instead of hand-editing marketplace configuration.
   `python3 scripts/plugin_dev.py prepare` wraps this preparation and validates
   the plugin and skills. See [the reload workflow](docs/development.md).
5. Validate from this plugin directory:

   ```sh
   python3 -m unittest discover -s tests -v
   git diff --check
   ```

   Run `plugin-creator/scripts/validate_plugin.py` against this plugin directory and
   `skill-creator/scripts/quick_validate.py` against each changed skill directory,
   using the installed skills' absolute helper paths. Resolve failures before
   completing the work and report any validation that could not be performed.
6. Review the final diff, stage the completed changes explicitly, and commit them
   in coherent groups. All work must be completed with a Git commit and a
   descriptive commit message, including documentation changes and outstanding
   work the user has asked to finish. Follow the existing message style, such as
   `docs: document developer workflow` or `feat: add reusable NICo connections`.
7. When updating a local installation, immediately after each plugin commit
   (including skills, references, scripts, assets, the manifest, or documentation), reinstall
   with `codex plugin add <plugin-name>@<validated-marketplace-name>`. This is a
   required step of an authorized local installation update; do not wait for a
   separate request or defer it until several commits have accumulated. Verify the
   installed version and changed files against the source. If unrelated uncommitted
   changes are present, preserve them and disclose if the reinstall includes them. If the
   refresh fails, report the failure and resolve it before claiming the plugin is
   ready to test.
   Use `python3 scripts/plugin_dev.py reload --no-bump` to run the install and
   compare the prepared version's complete installed file set with this checkout.
   CLI installation and fresh CLI discovery do not verify the running desktop
   catalog. Perform the desktop refresh yourself after each reinstall; this routine
   UI action is already authorized. Use screen controls to open **Plugins → Manage
   (gear)**, press **Ctrl+K**, search for `reload`, and select **Force reload skills**.
   The command is hidden from the task screen in the tested build. Inspect the
   current screen before navigation and verify the command is visible before
   selecting it; do not replay saved coordinates blindly. When a dedicated desktop
   tool is unavailable, discover usable screenshot/input capabilities. On the
   verified Linux X11 desktop, Python Pillow `ImageGrab` and `ctypes` calls to
   `libX11`/`libXtst` provide those controls; see the [screen-control procedure](docs/development.md#agent-operated-desktop-refresh).
   Do not hand this refresh back to the user merely because it is outside the CLI.
   Verify the actual `$nico` picker, preserving the user's draft and removing only
   your test input, then return to the original task. Keep command execution,
   picker contents, and fresh-task skill paths as separate evidence. A new task is
   still needed to test newly loaded instructions; do not create or submit a task
   solely for verification unless the user requested it. Report only the unverified
   portion as pending, with the concrete reason. Command registration in app code
   or an isolated backend test does not establish UI availability. Do not prescribe
   repeated app restarts as proof of refresh.
8. Check `git status --short` after committing and reinstalling. In the final
   response, report the commit hashes and messages, validation and reinstall
   results, and any remaining uncommitted work or blockers.

From the DANTE repository root, `just dsx-codex-plugin-test` runs the utility
suite. Keep this bundle self-contained: helpers and skill links resolve relative
to this directory in both a checkout and the installed plugin cache.
