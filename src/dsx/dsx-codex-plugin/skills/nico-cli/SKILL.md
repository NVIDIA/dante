---
name: nico-cli
description: Install NICo's nico-cli REST client (nicocli), configure named CLI profiles, and repair CLI authentication. Use when the REST CLI itself is needed; adding or managing a saved plugin connection belongs to nico-connect.
---

<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# CLI

Set up `nico-cli`, whose executable is `nicocli`, for the organization-scoped REST
API. It is the only NICo CLI this plugin installs or uses. Inspect what is present,
ask for missing choices, install/configure the client, and verify access using the
[REST CLI procedure](references/rest-cli.md). Reuse working installations and
credentials. This skill sets up the client, not a control plane or MCP server.
For requests to add a NICo deployment connection to the plugin, execute
[connection setup](../nico-connect/SKILL.md) instead. A CLI profile under `~/.nico/`
is distinct from the plugin's saved connection and native MCP registration.

Read [clear responses and resource links](../nico/references/response-presentation.md).
Explain the workflow and results without CLI or curl commands by default.
Show commands only when the user explicitly requests them, using only the requested
interface(s) and the shared command guidance. Summarize supporting checks and keep
authentication prerequisites separate from the resource workflow.
For instructional-only questions, follow the shared connected-stack how-to rules:
resolve existing access and ground the guidance in that stack. The setup workflow
below applies when setup is authorized.
Summarize the setup action and verified state; put documentation, nico-ui, and
evidence links in one final Resources list. Use the shared
[object-link contract](../nico/references/ui-links.md) for concrete Sites/resources.
A local CLI profile has no NICo object detail page.

## Establish the setup target

Follow [interactive prompts](../nico/references/interactive-prompts.md): missing
choices use input-tool cards, never inline chat questions. Verified defaults may
be selected within the user's delegated choices and authorized setup.
Discover facts automatically and present proposed settings for unresolved choices;
reuse the user's existing selections and authorization.

Read the [plugin connection registry](../nico/references/connections.md) before
asking for a target. Initial plugin onboarding uses the bundled read client when
sufficient; this skill is for cases needing an installed CLI. Reuse the connection's
routing and credential source and preserve its read-only scope.

When called by another NICo skill, retain its original task and target. Follow
the [shared access recovery workflow](../nico/references/access-recovery.md).

Determine:

- Installation host, OS/architecture, shell, existing binary paths/versions and
  toolchains; whether execution should be local, remote, or in an existing pod.
- Target environment and deployment release, existing source checkout or approved
  artifact, and preferred user-owned installation location.
- REST API base URL, organization, named config, and authentication method.

Discover local facts without asking the user to transcribe them. Inspect PATH and
configuration selectively; show only nonsecret target fields and whether credentials
are available. Ask one to three related questions at a time using available input
tools. Request paths or credential-source references, never passwords or private
keys in chat. Missing access need not block installing the binary.

## Install and configure within the requested scope

State the resolved install destination and connection target before changing them.
An instruction to install/configure authorizes those local steps; preserve earlier
authorization rather than asking again for every command. A live NICo task can include prerequisite user-owned client/profile setup through
the shared access recovery workflow. An explicit no-local-changes or plan-only
request remains restricted. Retain the calling workflow's environment and
infrastructure execution scope; client setup does not authorize infrastructure writes.

Match the deployment release where available and inspect the matching build files
and CLI help. Record the artifact version or source commit. Use an isolated build
directory for a new checkout; do not reset or switch a user's working checkout.
Prefer user-owned binaries and existing environment managers. Install missing
prerequisites only within the authorized setup scope; report any remaining toolchain
blocker instead of silently making system-wide changes. Do not run stack reset,
deployment, database migration, hardware registration, or trust-changing commands
as installation shortcuts.

Preserve existing environments. Create a named profile for a new target instead of
retargeting the default implicitly. Use `--config` and retain any required
environment isolation as described in the REST CLI procedure.
Update only intended fields in an existing profile, preserving unrelated keys and
permissions; a secret-bearing backup must
also stay private. Use restrictive permissions before writing credential-bearing
files (directory 0700, file 0600 on Unix). Keep them outside the plugin/repository.

Assemble secret values from local sources without printing them or placing them in
model-visible arguments. Parse config files without dumping their contents; filter
subprocess output before returning any secret-bearing error. Never use shell tracing
or unredacted environment dumps. A token command is executable code: use the user's
trusted command and do not run an unreviewed downloaded helper. Keep TLS verification
enabled and use the deployment's real CA/hostname.

## Verify and hand back a usable CLI profile

Verify the installed binary by absolute path and then in a fresh shell. If PATH
needs a change, make one minimal, idempotent edit for the actual shell within setup
scope; otherwise report the remaining step. Check for a different binary shadowing
the installation. Installing a binary alone does not establish live access.

Follow the client's reference to authenticate and make a bounded, nonmutating
request against the intended endpoint. Validate the effective target even when a
named profile was selected. Do not initialize organizations, create test resources,
or change server policy merely to make a connection check pass. For failures,
separate local install, network/TLS, authentication, and authorization problems;
avoid repeating an unchanged failure more than twice. Interactive login may require
the user's action; state the exact next step without collecting secrets in chat.

Report the client's absolute path and version/source ref, CLI profile,
REST API endpoint and organization, verification performed, and any remaining
blocker. Follow the shared
[browser-link guidance](../nico/references/connections.md#present-connection-targets-and-browser-links)
when presenting endpoints. Verify a reusable CLI invocation with the selected
config/profile and any required environment isolation or routing, not just a
one-off diagnostic command. Include the invocation only when the user requests
commands; provide a curl equivalent only when requested. Distinguish
**installed**, **configured**, and **authenticated access verified**. If setup was a
prerequisite for a healthcheck, onboarding, or another NICo operation, return the
connection references and invocation context to that workflow and resume it in
the same task. Do not finish with only a setup summary or a command for the user
to rerun the original request.
