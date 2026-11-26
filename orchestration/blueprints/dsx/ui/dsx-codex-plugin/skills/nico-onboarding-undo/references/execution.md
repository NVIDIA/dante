<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Rollback execution and verification

Use the same saved REST connections and protected journal as
[forward execution](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico-onboarding/references/execution.md). The helper
revalidates pinned endpoint/org/API/Site targets; switching the default does not
retarget a run. It sends no writes during `plan` or `check`. `check` saves local
observations. `apply --execute` sends exactly one DELETE after checking order,
provenance, identity, and the current state. It never uses force or cascade.

## Establish ownership

| Forward record | Undo behavior |
| --- | --- |
| Never executed plan | No change |
| Acknowledged POST with exact returned ID | Delete only that ID, after consumers are gone |
| Step 7 association with captured `instanceTypeId: null` | Remove only the recorded Machine/type link; preserve the Machine |
| `disposition: reused` | Preserve and revalidate its identity/settings/readiness |
| `disposition: derived` Step 9 block | Wait for its recorded allocation's deletion to remove it; never directly DELETE the child |
| Acceptance of an account created in this run | Remove through the provider's recorded account creation after allocations are gone |
| Acceptance of an existing invitation | Block: no verified inverse to Invited |
| Newly registered/discovered hardware | Block: registration deletion cannot restore pre-discovery hardware state |
| Unacknowledged write or legacy `external`/unknown record | Block pending ownership reconciliation; a matching name or reconciled ID alone is insufficient |

The run file is trusted local bookkeeping, not cryptographic proof. Do not edit
it to relabel an unknown object as created or fabricate `acceptedAt`/`before`.
For an older run, inspect its original requests, accepted responses and pre-run
evidence. Prepare a separately reviewed recovery plan if that evidence proves the
exact inverses. Never manufacture a pre-run snapshot from today's inventory.
Missing evidence limits rollback; preserve uncertainty rather than widening scope.

## Reverse order and live dependency review

Paths are relative to `/v2/org/{org}/nico`; verify the selected deployment's
OpenAPI before execution. Use the exact recorded ID, never list-and-delete by name.

| Order | Inverse | Required live checks |
| --- | --- | --- |
| 13 | `DELETE /instance/{id}` | Exact tenant/site/VPC/type/OS identity; track its placed Machine and wait for release |
| 12 | `DELETE /operating-system/{id}` | No remaining instances using this tenant-wide OS, including other Sites |
| 11 | `DELETE /vpc-prefix/{id}` or `/subnet/{id}` | No remaining instance interfaces using it |
| 10 | `DELETE /vpc/{id}` | No instances, secondary-VPC references, prefixes, or subnets |
| Optional fabric | `DELETE /nvlink-logical-partition/{id}` then `/infiniband-partition/{id}` | No VPC defaults, instances, or fabric interfaces using them |
| 9 | `DELETE /allocation/{id}` for network | Tenant address consumers gone; wait for recorded derived IP Block disappearance |
| 8 | `DELETE /allocation/{id}` for compute | No remaining instance consumption |
| 7 | `DELETE /instance/type/{typeId}/machine/{machineId}` | Machine Ready/Reset, no Instance, same recorded type, no conflicting reservation; verify null association afterward |
| 6 | `DELETE /instance/type/{id}` | No allocations or associations, including those outside the run |
| 5 | `DELETE /tenant/account/{id}` as provider | Only a run-created relationship, with no remaining allocations across any Site |
| 2 | `DELETE /ipblock/{id}` | Only a run-created root; no allocations, derived blocks, or address consumers |

The association endpoint uses Machine ID in the reviewed contract; older versions
also accepted a separate association ID. Verify the deployment's path contract;
do not substitute a guessed ID. Registered Sites, pre-existing Expected Machines,
discovered Machines, and unrelated tenant workloads remain intact.

Read complete dependent collections in their actual organization context. Check
nested interfaces, allocation constraints, and secondary VPCs, not just top-level
IDs. The helper enforces reverse guide order and canonical scope; it does not
discover every possible consumer across organizations. The skill performs that
dependency review, and NICo enforces current server-side constraints. A 409/4xx
does not authorize deletion of a blocking shared resource. Reconcile it and report
what remains; no forced cleanup or automatic retry is available.

## Apply, wait, and resume

Agent-side commands, with resolved private run paths and action names:

```sh
python3 <plugin-root>/scripts/nico_undo.py plan --run /user/state/nico/demo.json
python3 <plugin-root>/scripts/nico_undo.py apply --run /user/state/nico/demo.json --action launch --execute
python3 <plugin-root>/scripts/nico_undo.py check --run /user/state/nico/demo.json
```

The preview lists `operations`, `preserved`, and `blockers`. Apply the first
remaining executable action, check again, and advance only after `restored`.
`derived` operations are read-only convergence barriers. Keep calls short; use
the forward guide's bounded polling (normally up to twelve minutes per stage)
and stop with pending state at its deadline. Do not add an unrequested monitor.

The journal saves an uncertain delete attempt **before** network I/O, then
acceptance before polling. A repeated apply cannot resend it; check canonical
state after crashes, disconnects, or malformed responses. A 404 is accepted as
absence only alongside complete same-context collection evidence and visible Site.
401/403, incomplete pagination, wrong identity, and changed connections block.
Repeated undo of already absent IDs issues no DELETE. Once undo starts, forward
mutations on that journal are disabled. Use a new run after completion.

For an Instance's placed Machine, the helper records `machineId` when observed
before deletion and verifies release with the run's provider connection. Also
inspect actual placement and release during the skill's dependency review if a
deployment omits it. Do not conclude readiness for another demo from a missing
Instance alone. Preserve raw diagnostics outside the plugin; never store tokens,
BMC credentials, cloud-init, iPXE, or guest data in the journal.

The helper's `restored` means all tracked inverses and preserved-resource checks
passed. Before reporting the full reset, account for every authorized forward
mutation, shared consumer review, derived cleanup, and placement release. If any
is unrecorded or unverified, report partial reset and its exact next check.
