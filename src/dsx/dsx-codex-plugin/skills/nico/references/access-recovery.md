<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Recover access and resume the requested task

During a booth demo, inspect through prepared access and explain unavailable
reads. Run this recovery workflow only when the docent requests access maintenance;
a status or health question alone does not start setup.

Use this workflow when a requested live NICo operation encounters a missing client,
incomplete connection, or failed authentication. Instructional questions follow
[grounded how-to guidance](response-presentation.md#ground-how-to-guidance-in-the-connected-stack):
retain the selected stack and report access gaps; missing live access does not
trigger setup merely to explain a procedure. Preserve the original task, target, and
resource scope throughout setup. Read and execute the linked skills yourself in
the same task; mentioning `$nico-cli` is not a handoff.

## Discover and choose the next step

Follow [interactive prompts](interactive-prompts.md) for every missing input or
setup choice. Discovery can proceed without questions; selecting new connection
settings uses cards for unresolved choices. When the user has delegated those
choices within authorized setup, state verified defaults and proceed. Preserve
the selected target and scope; do not invent missing facts or use inline questions.

First list the plugin-owned [connections](connections.md). Reuse the selected
record and renewable credential source. For first-time plugin access, execute
[plugin onboarding](../../nico-connect/SKILL.md), save and verify a connection,
and resume the original read workflow. Do not require CLI installation when the
native MCP tools or bundled REST/MCP read client already serve the task. If only
the native catalog is missing, verify registration and use bundled MCP while catalog
refresh is pending; do not diagnose this as a missing NICo deployment.

Check PATH, user-owned binary locations, selected config overrides, and named
profiles under `~/.nico/`. Inspect relevant workspace documentation and known
local deployment/launcher configuration for connection references. Keep discovery
bounded to those locations and user-provided paths; do not crawl unrelated projects
or print secrets. A missing default profile or PATH entry does not establish that
no usable connection exists. Reuse an appropriate connector or direct REST access
when already configured instead of installing an unnecessary client.

If the selected MCP endpoint or its Codex registration needs repair, follow
[connection setup](../../nico-connect/SKILL.md). If the operation needs CLI access
that remains missing or broken, load [CLI setup](../../nico-cli/SKILL.md)
and carry it out for `nicocli`.
Install/configure the user-owned REST client and a named connection profile as
prerequisites to the requested live operation, unless the user explicitly forbids
local changes or requests a plan only. Preserve existing profiles and defaults.

Ask only for missing information that discovery cannot supply. For a completely
unconfigured session, explain that you are setting up access and will then resume
the original operation. Ask which environment to connect to and, if known, its API
URL, organization, and existing profile or credential-source path. Accept a
deployment location or setup guide when the user does not know the technical fields;
inspect it to derive them. Never ask for tokens, passwords, or private keys in chat.
Continue independent installation/preparation while waiting for required answers;
do not guess the target, identity, or credentials.

Missing local access does not imply a missing deployment. If the user actually
needs site or tenant resources created, use [resource provisioning](../../nico-onboarding/SKILL.md)
for that requested scope. A healthcheck alone does not authorize infrastructure
creation or deployment. If there is no deployment at all, establish the intended
deployment path with the user; neither client setup nor onboarding provisions a
control plane.

## Verify and return

### Diagnose a refused local endpoint

`curl` exit 7 / connection refused precedes authentication. Keep the saved target
and establish the host context first: loopback means the host running the command.
For a known Kubernetes deployment, inspect its Service ports, ready EndpointSlices,
controller desired/ready replicas, and pod states using the selected context.
NodePorts are commonly implemented by packet rules, so absence from `ss` alone
does not prove a port is wrong. A correct Service with no endpoints and zero
desired replicas is a stopped workload, not a reason to invent another URL.

Inspect the deployment repository's supported lifecycle procedure and saved state
before restarting anything. A partial stop can leave some dependencies running
and application controllers at zero. Within existing recovery authorization,
resume the installed stack with its recorded replica counts and persistent data;
do not reset/redeploy the cluster or create another service as an access workaround.
If recovery is outside the requested scope, state the verified prerequisite and
describe the supported recovery action in prose. Show recovery commands only when
explicitly requested, following
[presentation](response-presentation.md#show-commands-only-when-requested).
Do not present dependent provisioning as ready to run.

If resume exposes `ErrImageNeverPull`, verify the exact desired image and existing
local build/runtime caches. Restore only matching artifacts within authorization;
do not substitute a different tag or rebuild/reseed the stack silently. Disk-driven
image garbage collection can remove stopped local images independently of node
DiskPressure. Fix retention through the deployment's maintained image workflow
when this is the established cause; do not relax global disk thresholds merely to
make an access check pass.

After transport recovery, verify the selected client's credential exchange and
metadata read. For a CLI/curl failure, verify the actual shell flow using
[verified shell authentication](cli-and-auth.md#verified-shell-authentication).
A working helper/MCP token does not validate a separately written curl form body.
Summarize recovery and verification; do not reproduce commands unless requested.
Then inspect relevant resource inventory before retrying a create: refused
connections did not reach the API, but other attempts may already have succeeded.
Keep an ambiguous create response distinct from a transport failure before connect.

### Resume the original task

CLI setup must verify a bounded authenticated read against the selected target.
Carry its absolute binary path, config/profile path, organization, and required
routing/environment isolation back to the original workflow. Resume that workflow
automatically; do not stop after installation or ask the user to invoke it again.

For network/TLS or authentication failures, use the setup troubleshooting procedure
and retry only after a relevant change. Do not weaken TLS, change server trust, or
grant roles to make a check succeed. After two unchanged failures, require new
evidence or the specific missing operator action rather than cycling through setup.
If login requires human interaction, prepare the profile and describe the required
login action in prose; include raw commands only when requested. Continue when it
is completed. A 403 may limit one resource class; continue permitted checks without
treating it as a reason to reinstall the client.

If an external prerequisite remains unavailable, report what setup completed and
ask for the specific missing input/action, retaining the original task's resume
point. An inconclusive health result is appropriate when access cannot be obtained,
setup was declined, or the user explicitly restricted changes; it is not the default
response to a fresh installation. Never claim live checks ran before access works.
