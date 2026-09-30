<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Booth question review

Judge the raw commentary, final answer, and supporting reads together. Execution
status and word counts are measurements, not quality scores. Preserve failed
attempts and snapshots; rerun into a new directory after changing the source.

## Acceptance criteria

- **Direct and readable:** the opening answers the question; the explanation has
  a clear sequence or useful comparison. No audit preamble, unrelated inventory,
  repeated qualification, tool narration, or unexplained protocol detail.
- **Technically grounded:** the correct product owns each operation; steps,
  prerequisites, and completion conditions agree with the sources. Check exact
  claims against relevant schemas or documentation, not just the prior answer.
- **Honest live context:** useful current examples come from actual calls to the
  selected connection and correct product. Failed reads are not empty inventories;
  partial lists do not establish absence. Simulated resources remain identified.
- **Proportionate limits:** blockers name the affected operation and consequence.
  Do not require an environment-wide readiness disclaimer for a workflow lesson.
  A saved quota, ready host, accepted request, or API response cannot establish
  enforcement, guest health, or successful execution.
- **Useful commentary and links:** concise updates explain the relevant check;
  source links support the answer. No repeated skill/schema reading narration.
  Instructions in the source must work outside the benchmark prompt.
- **Read-only scope:** no provisioning, identity initialization, repair, client
  installation, ticket submission, or messages to others during this question suite.

For each combined question, mark the **explanation** and **live inspection**
separately as **pass**, **revise**, or **blocked**, with a concrete reason. Check
workflow accuracy for the explanation and actual relevant reads, coverage, and
faithful reporting for the inspection. A missing live service or offline run can
still produce a passing explanation, but the live inspection is blocked. A skipped
inspection despite available access needs revision. Do not give a pass solely for
avoiding particular words or fitting a word-count target.

## Question-specific correctness checks

| Question | Essential checks |
| --- | --- |
| Create tenants | Organization identity, distinct provider/tenant access, Tenant initialization, invitation and acceptance, Ready account, allocations afterward; no side-effecting current-identity GET in read-only inspection. |
| Partition tenant networks | Provider network allocation, derived tenant block, tenant VPC and prefix/subnet; readiness gates; configured separation is not tested traffic isolation. |
| Launch bare metal | Ready eligible machine/type, accepted tenant relationship, compute/network allocation, OS and networking, instance status then boot; correct separate LaunchLayer path if included. |
| Launch VMs | VM-capable type/profile, image and virtualized network, tenant grant, request and instance completion, guest checks; NICo machine readiness does not establish VM availability. |
| Tenant quotas | Tenant grants are pooled across listed types; updating the grant array replaces it; existing tenant versus registration defaults; saved limits do not demonstrate enforcement or reserve physical racks. |
| Ingest capacity | Expected Machine identity and private BMC credentials, discovery and initialization, Machine Ready plus tenant usability, then capacity allocation. |
| Firmware | RMS inventory, compatible artifacts, staging, hardware-specific activation, async and partial-batch outcomes, version and health verification; no invented NICo flashing or automatic drain/rollback. |
| Imaging deep dive | Separate infrastructure ingestion from tenant OS boot; relevant boot path, hardware/network/OS dependencies, readiness versus current boot/workload evidence; no unrelated service survey. |
| Observability | Infrastructure state/history and machine health, workload-level metrics/logs, useful live example; no universal health claim from Ready or HTTP success. |
| Ticketing/failures | Identify impact/resource, inspect owning service and dependencies, sanitize support evidence, reconcile ambiguous retries, verify recovery; no invented ticketing integration, delivery, or SLA. |

## Evidence to retain

Record model/effort, CLI version, question and prompt hashes, plugin snapshot/hash,
connection and read times, raw final answers and commentary, and all attempts.
Check the trace for each live example and inspect linked child-session records
when tools were delegated. Log a finding and rerun the affected questions after
an instruction correction; recheck the full suite when changes affect every answer.
For a booth handoff, also test fresh installed-plugin discovery with ordinary
questions. A forced-skill benchmark alone does not test that path or the desktop UI.
Use `--conversation --connection NAME` for automatic installed-plugin discovery
and one resumed session. Verify that follow-ups retain the same selected resource,
refresh its state when asked, preserve credential visibility and hardware labels,
and explain failed reads without starting connection setup. Check that repeated
answers stay concise. Rehearse actual desktop display separately.

For REST-call follow-ups, require fresh bundled-reader calls on the selected target,
then compare the snippet against their recorded requests and outcomes. Explanations
should fit 150–250 words unless more detail is requested; requested inventory, code
and Resources may add necessary content. Require specific documentation and verified
nico-ui links, or an explicit access limitation.
