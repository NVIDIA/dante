<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Execution, state, and resumption

Use [response presentation](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico/references/response-presentation.md) for
user updates: chosen settings, action, observed state, and result, with links in
one bottom Resources list. The commands and schemas here support agent execution;
show commands to the user only when explicitly requested. Keep detailed output
and exact IDs in run artifacts unless needed or requested.
Verified defaults may be selected within existing authorization. Missing required
facts or execution authorization still need input.

## Execute through REST

Use authenticated REST calls against the saved connection. Read with the bundled
reader and perform authorized writes through the workflow helper described below.
Resolve paths and request schemas from [operations](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico-onboarding/references/operations.md) and the deployed
OpenAPI contract. Serialize JSON with a proper encoder; never construct executable
shell fragments from user strings. Validate CIDRs with an IP parser and check
allocation bounds. Use bounded HTTP requests, respect rate limits, and retain safe
HTTP status summaries on failure.

Before writes, verify the saved REST base, organization, API segment, and identity.
Provider and tenant may require distinct saved connections or one identity permitted
in both. Identity retrieval endpoints can initialize entities; include those calls
only in authorized setup, never as strictly observational discovery.

Do not copy DANTE's browser proxy URL into a direct NICo connection. Use the actual
configured REST base, or a deliberately configured authenticated proxy. DANTE's
development service-account credentials remain server-side.

## Request and output hygiene

Keep tokens and BMC credentials in configured credential sources, not model-visible
arguments, chat, or a journal. Sensitive JSON must be assembled without displaying
secret values; use a protected temporary file (owner-only permissions) or stdin.
Do not write credentials, iPXE, cloud-init, or raw response bodies into source files.
Avoid shell tracing and verbose HTTP logs. Redact echoed request data from errors. Retain
only safe summaries and IDs; clean up temporary sensitive files after submission.
Write-only credential fields cannot be compared on read-back; their absence is not
failure and should not trigger resubmission.

## Durable action records

Use `scripts/nico_workflow.py` from the resolved plugin root for multi-step work.
Keep the run file and protected request files outside the plugin checkout/cache,
normally under `~/.local/state/nico/onboarding/`. Choose a distinct run name. The
helper writes a private atomic journal, pins the connection target, records the run
scope, and retains per-action step numbers, expected identity/scope, accepted IDs,
observed status, and next checks. It stores a request path and digest, never the raw
body. Choose `full`, `tenant-capacity`, or `instance` scope to match the user's request.
The scope is descriptive run metadata; it grants no authorization and does not
automatically select or execute the permitted steps.
For a full provider-to-tenant run, initialize with the provider connection and
select the tenant connection on its actions. This preserves Site and Machine
visibility during rollback after the last tenant allocation is removed.

```sh
python3 <plugin-root>/scripts/nico_workflow.py init --run /user/state/nico/demo.json --connection lab --site SITE_ID --scope full
python3 <plugin-root>/scripts/nico_workflow.py plan --run /user/state/nico/demo.json --action-file /user/state/nico/vpc-action.json
python3 <plugin-root>/scripts/nico_workflow.py show --run /user/state/nico/demo.json
```

Action files contain concrete resolved values, not API bodies. Example shape:

```json
{
  "name": "create-vpc",
  "step": 10,
  "connection": "tenant-lab",
  "method": "POST",
  "path": "vpc",
  "requestFile": "/user/private/nico/vpc-request.json",
  "expected": {"name": "chosen-vpc", "siteId": "resolved-site-id", "networkVirtualizationType": "FNN"},
  "readyStates": ["Ready"],
  "dependsOn": ["network-allocation", "tenant-ipblock"]
}
```

The request file is the separately validated API body with owner-only permissions.
Include all requested identity/scope fields and other stable selected fields in
`expected`; exclude credentials, boot content, and signed URLs. The named
dependencies must already be journaled. For different provider/tenant identities,
select their saved connections explicitly; they must address the same deployment.

After the concrete action and execution are authorized:

```sh
python3 <plugin-root>/scripts/nico_workflow.py apply --run /user/state/nico/demo.json --action create-vpc --execute
python3 <plugin-root>/scripts/nico_workflow.py check --run /user/state/nico/demo.json --action create-vpc --wait-seconds 30
python3 <plugin-root>/scripts/nico_workflow.py resume --run /user/state/nico/demo.json
```

`apply` sends one supported guided POST, single-machine association POST, or
tenant-acceptance PATCH. `--execute` records execution intent; it does not grant
user authorization. The helper checks
declared dependencies again, saves uncertain state before sending, and saves the
accepted ID before polling. It rejects duplicate request identities within the run
and refuses automatic resubmission. This does not prove uniqueness across other
runs or live resources: discover and verify existing matches before planning.
`check` and `resume`
perform only reads; `resume` checks recorded actions rather than scheduling later
steps. Use short polling calls so the task remains responsive.

For a reused resource, use `record --run PATH --action-file PATH`
with `name`, `step`, `connection`, exact `detailPath`, `expected`, `readyStates`,
and `dependsOn`, plus `disposition: "reused"`; omit `method`, `path`, and `requestFile`.
Record only resource types that belong to that numbered step. A missing disposition
is `unknown`, which blocks automatic undo. Do not mark a directly created resource
as reused. Use `plan`/`apply` before writes so accepted IDs and provenance survive
interruptions. Unsupported direct mutations need separate before/after evidence
and an explicitly reviewed recovery plan.

Record the Step 9 tenant IP Block as `disposition: "derived"` with `dependsOn`
naming its network-allocation action when that allocation was created by this run.
For a pre-existing network allocation and its existing tenant block, record both as
`reused`. Verify the actual allocation constraint's `derivedResourceId` before
recording the child. Undo removes the parent and waits for the child; it never
directly deletes derived blocks.

Choose milestone gates that remain true after the next authorized stage succeeds:

| Milestone | Durable record gate | Separate current requirement |
| --- | --- | --- |
| Step 4 · Machine discovered | Exact `machine/ID`, selected `siteId`, and `readyStates: ["Ready", "Reset", "InUse"]`; retain the Expected Machine → Machine link | A new association or placement needs current healthy, unassigned Ready/Reset capacity; InUse proves discovery, not availability |
| Step 5 · Tenant invitation exists | Exact account/provider/tenant identity and `readyStates: ["Invited", "Ready"]` for the invitation action | Acceptance is a separate action/gate with `readyStates: ["Ready"]`; allocations depend on acceptance, not merely invitation |
| Step 7 · Machine associated | Exact machine/site/type fields with `readyStates: []` and `requireFields: ["instanceTypeId"]` | Placement eligibility must be checked again before launch |

For Step 4, the detail path pins the Machine ID and `expected` pins its selected
site. Verify the exact existing type association through Step 7 when applicable;
do not freeze an initially absent type in the discovery record, because Step 7
intentionally adds it. After launch, the same Machine may be InUse and still satisfy
the discovery milestone. Likewise, accepting an invitation moves its account from
Invited to Ready without invalidating the earlier invitation milestone. These
broader milestone states never establish eligibility for another launch or remove
the independent Ready acceptance gate.

For a new Step 7 association, use a protected request file containing exactly
`{"machineIds":["RESOLVED_MACHINE_ID"]}`. Plan and apply one Machine at a time.
The helper reads the exact Machine immediately before the write, requires an
explicit null type and Ready/Reset unassigned capacity, and captures that baseline.
The action verifies the stable link separately from transient placement readiness:

```json
{
  "name": "associate-machine",
  "step": 7,
  "connection": "provider-lab",
  "method": "POST",
  "path": "instance/type/RESOLVED_INSTANCE_TYPE_ID/machine",
  "requestFile": "/user/private/nico/association-request.json",
  "expected": {"siteId": "RESOLVED_SITE_ID", "instanceTypeId": "RESOLVED_INSTANCE_TYPE_ID"},
  "readyStates": [],
  "requireFields": ["instanceTypeId"]
}
```

For an already-correct link, use `record` with `detailPath: "machine/ID"`,
`disposition: "reused"`, and the same gate; omit request/method/path fields.

This verifies the exact selected association, not availability for another launch.
Check Ready/Reset, health, ownership, and unassigned placement eligibility before
association and again for the selected placement candidates immediately before
launch; NICo remains authoritative for allocation and placement. A Machine can
become InUse after this run launches its Instance while the association remains
correct. Do not interpret that expected transition as a broken association or
reapply the association to force a Ready status. On resume, distinguish previous
discovery/placement milestones from the current Instance's use of that machine.

Other resources whose gate is a populated field can also use `requireFields`
with `readyStates: []`. Checking the Expected Machine's `machineId` still requires a separate check
of that exact discovered Machine. An allocation and its derived tenant IP Block
also need separate gates. Instance boot confirmation uses status history after
the Instance's own Ready check.

For an uncertain write, discover its exact scoped candidate without resending.
Then use `reconcile --run PATH --action NAME --detail-path vpc/RESOURCE_ID`, which
reads the candidate and validates expected fields. If absence or uniqueness cannot
be established, retain uncertainty; do not create another resource to force progress.

`skip` accepts only optional fabric steps `9-ib` / `9-nvlink` and address-space
Step `11` for FLAT networking. For example:

```sh
python3 <plugin-root>/scripts/nico_workflow.py skip --run /user/state/nico/demo.json --step 9-ib --reason 'Site has no InfiniBand'
```

Use the actual observed reason. A skip records a guide decision; it does not
establish readiness or authorize bypassing a required dependency. A step with
recorded operations cannot also be marked skipped.

The helper is an action journal, not the complete conversational guide. Preserve
the current numbered step, relevant choices, and created/reused disposition in the
task's nonsecret handoff; put its journal link in the bottom Resources list.
Revalidate the first unsatisfied gate when resuming. Records are
evidence, never new permission; preserve authorization and confirm missing scope
when moving to another task.

## Verify, wait, and stop accurately

After an accepted write, immediately save the returned ID before polling. Validate
the response ID, expected org/site/tenant relationships, and schema shape. A 2xx
with malformed/mismatched data is not success. Read canonical detail and refreshed
inventory; compare stable requested fields where returned, allowing documented
response-only enrichments. Do not accept unchanged unrelated resources as progress.

Default to a bounded polling window comparable to the UI: every 3 seconds, up to
240 observations (about 12 minutes) per asynchronous stage, unless the user or
endpoint calls for another bound. Keep individual waits short enough for updates;
respect Retry-After/backoff. Report meaningful transitions, blockers, and the next
check during a long wait rather than repeating “still checking.” Keep detailed
polling evidence in the journal. Hardware ingestion may need a later resume. Distinguish
API `Ready`, `Reset`, `InUse`, `Registered`, `Invited`, and history `BootCompleted`; see stage
rules. Boot confirmation is a separate asynchronous stage after instance readiness,
with the same default bound. A user-specified total time limit caps all stages,
including boot confirmation. Do not create more resources merely because
convergence is slow.

- Stop dependent writes on `Error` or a nonretryable authorization/validation failure.
- On 401/403, resolve the selected auth/context; do not retry across organizations or
  broaden privileges automatically.
- For transient read failures (network, 408/429/5xx; a brief post-create 404), retry
  within the bound. Persistent 404 for a recorded resource requires reconciliation.
- For timeout, report pending plus the last observation and next check. Don't call
  onboarding complete or silently extend into an unbounded background monitor.
- For ambiguous writes (timeout/disconnect/5xx), do not blindly resend. Locate by
  saved ID or exact scoped identity and verify the intended fields. If absence or
  uniqueness cannot be established, mark uncertain and resolve it before retrying.
- On resume, revalidate endpoint/org/site and GET recorded IDs. Resume the first
  unsatisfied dependency with its original UI step number and title; put its
  documentation, object, and journal links in Resources. Ignore site-wide progress
  bars and matches on name alone.
- Leave accepted resources in place on failure. Deletion, global trust changes,
  reimaging, and cleanup of existing shared resources require separately established
  scope; they are not automatic rollback steps.

## Reset for another demo

Use [Undo onboarding](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico-onboarding-undo/SKILL.md) when reset is requested.
By default it lists live tenant Instances and releases the selected one through a
separate release record, preserving foundation resources and this journal's history.
After verified Machine release, initialize a distinct run and revalidate/reuse the
foundation in guide order. An explicitly requested full saved-run rollback uses
`nico_undo.py`; once that rollback starts, forward writes on its journal are disabled.
