<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Guide the user through the web UI sequence

Read [the ordered steps](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico-onboarding/references/steps.md) for the exact UI titles, purpose, and official
documentation links. Follow [interactive prompts](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico/references/interactive-prompts.md)
for input. Keep the selected site, provider organization, tenant organization,
current step, resource IDs, and authorization across the conversation.
Follow [response presentation](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico/references/response-presentation.md): keep
updates concise and put official documentation and evidence links in one
deduplicated **Resources** list at the bottom of each response. Question cards contain concise plain text; their links belong in the
preceding assistant response's Resources list, without duplication in the card.

## Start at Step 1

A bare invocation means “walk me through Guided onboarding.” Briefly introduce
its three phases, then begin **Step 1 of 13 — Use the registered Site**. Do not
ask the user to choose an outcome, scenario, Site/Tenant/Both, or a stopping point.
An explicit scope such as “capacity only” still limits the guide.

Resolve the saved connection and its selected site. Verify the site's detail and
show its name, Registered state, and online state; keep its exact ID in the journal
and put Step 1 documentation links in Resources. An unresolved target
needs input. For an authorized default-driven run, select a sole eligible verified
Site, state that choice, and proceed. Ambiguous targets still require selection.
Site registration is a deployment prerequisite; this guide does not install NICo.

If the site was already selected and verified, record Step 1 as reused and move
directly to Step 2. For example, a selected Registered site with no root IP Blocks
needs the overlay pool inputs next, even if Ready machines and a tenant account
already exist. Their readiness does not bypass the missing network foundation.

## Repeat one step at a time

1. Announce **Step N of 13 — UI title** with the chosen setting, intended action,
   and observed state. Put its official guide/API links in
   the response's bottom Resources list, including for reuse and optional skips.
2. Discover the exact eligible resources for this step and show relevant existing
   values. Do not ask the user to transcribe facts available through the API.
3. When required input is missing, ask one focused plain-text question, or up to
   three related fields. Include the step number and meaningful names/values;
   keep documentation links in the preceding response's Resources list.
   Do not ask which workflow the user wants to test.
4. State the concrete settings and practical effect. If default selection and
   execution are already authorized, choose verified defaults within scope and
   proceed. Otherwise collect the missing choice or authorization through an
   eligible input tool. Do not require another approval merely to poll a result.
5. Execute, save the returned ID immediately, and verify the documented gate.
   Report the verified result, then advance without a
   “continue?” prompt. On failure, state the blocker and retained resume point.

A reused resource still gets its numbered step, setting, reuse action, and readiness
result, with links in Resources and exact IDs retained in the journal. Do not
repeatedly print the entire roadmap or collect VPC, OS, or launch settings during
provider setup.
For a plan-only walkthrough, label each proposed action unexecuted; never treat
planned dependencies as verified resources.

Keep schemas, IDs, and verification logs in run artifacts unless needed to explain
a decision or requested. Show commands only when explicitly requested, following
the shared presentation rules. Report meaningful state changes and
material blockers. During a long wait, explain the current gate or next check;
avoid repeated “still checking” updates. Accepted, Ready, and confirmed boot remain
separate outcomes.

## Inputs as their step is reached

| Step | Collect only what remains unknown | Discover and verify |
| --- | --- | --- |
| 1 · Site | Target if not already selected | Registered site, online state, ownership, capabilities |
| 2 · Root IP Blocks | Name, configured network CIDR, routing/protocol choices | Existing Ready provider blocks; whether blocks are reported automatically |
| 3 · Expected Machine | Hardware manifest or BMC MAC/chassis serial; protected credential-source path; required host options | Exact site/hardware matches and existing discovery links |
| 4 · Discovery | Only a missing operator prerequisite when blocked | Exact Expected Machine → same-site Machine; Ready/Reset for new capacity, InUse preserves an existing discovery milestone but does not establish availability |
| 5 · Tenant Account | Tenant organization; tenant-admin connection if missing | Matching provider/tenant relationship, invitation/account ID, tenant ID and Ready state |
| 6 · Instance Type | Name and hardware shape chosen from actual inventory | Site-local types and actual machine capabilities |
| 7 · Associations | Eligible machines to associate, unless already selected | Unassigned Ready/Reset hardware at the same site and exact type links |
| 8 · Compute Allocation | Name and reserved machine count | Selected tenant/type/site and available capacity |
| 9 · Network Allocation | Name, root pool if ambiguous, and child prefix size | Registered allocation and its Ready derived tenant IP Block |
| Optional fabric | Supported InfiniBand/NVLink needs, then partition settings if selected | Tenant/site prerequisites, supported devices, Ready existing partitions |
| 10 · VPC | Name, supported networking type or explicit site default | Tenant allocation, site capability, optional fabric defaults |
| 11 · Address space | Name and prefix size | Ready tenant block and matching VPC; FNN Prefix vs classic Subnet; FLAT skips |
| 12 · Operating System | Name and protected iPXE file path or compatible existing OS; phone-home/override choices | OS readiness and compatibility; raw iPXE is tenant-scoped |
| 13 · Instance | Name and remaining placement/network/OS/boot choices | Exact dependencies and launch effects; Ready, then separate BootCompleted history |

Propose coherent names from a prefix the user supplied. Translate fields into
ordinary terms: compute reserves a machine count; a network allocation reserves
an address block of the chosen prefix length. Derive JSON and IDs yourself.
Optional features stay optional. Explain simulated hardware's limits when verified;
do not claim that a simulator instance will run a real OS or support SSH.

For a local test at Step 2, if no tenant overlay range is configured, offer to help
choose a test range instead of requiring the user to know a CIDR. Inspect the
existing NICo blocks and configured host, cluster, and site networks for overlaps,
then propose a bounded range with its actual size and intended use. State any
unverified overlap checks; do not reuse admin or underlay ranges as tenant overlays.
When the user authorized default selection and creation, state the verified range
and effect and proceed within that scope. Otherwise collect the unresolved choice
or execution authorization. Asking for help or selecting test settings alone does
not authorize creation.

## Defaults and credentials

The UI defaults root blocks to IPv4/DatacenterOnly, Expected Machines to DPF enabled
and lockdown preserved, and OS definitions to phone-home and user-data overrides
enabled. Check relevant defaults against the environment and existing authorization;
state selected values, asking only when a required choice remains. Confirm DPF is
configured before selecting it. Never copy placeholder CIDRs, boot URLs,
demo credentials, sample packages, or hardware properties into live requests.

The Instance form has its own phone-home setting. Carry the chosen boot-verification
policy into both OS and Instance bodies. Take credentials, iPXE, and cloud-init
from configured sources or protected files, never chat text. Keep boot contents and
secret values out of cards, logs, and progress records.

Follow the shared prompt contract for required answers and
[desktop recovery](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico/references/desktop-prompts.md) for a missing or
collapsed card. Preserve the user's draft, choices, and control of submission.
A complaint about the skill during a development test means diagnose and fix that
behavior while preserving the current step and supplied choices. Do not treat a
test response as live provisioning authorization.
