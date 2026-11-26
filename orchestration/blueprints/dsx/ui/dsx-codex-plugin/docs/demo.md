<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Live NICo demonstration and operator observations

Use the actual NICo deployment for the booth demonstration. The intended story is:
inspect available capacity, launch one explicitly selected instance, observe its
actual convergence, and explain its dependencies or blockers with evidence. Keep
the full Dante Guided onboarding sequence for the longer walkthrough; a short
demonstration can explicitly request an instance using an existing foundation.
Do not introduce a scenario menu into a bare `$nico-onboarding` invocation.

## Open the question picker

Run `bash launch-codex.sh` from the demo installer directory, then use `$dsx-demo`
in the opened workspace. Setup and launch prepare the page before inference;
showing it requires no model tool call. For a custom model desktop, enable
`--dsx-demo` once in the [desktop launcher](codex-desktop.md).
Question submissions preserve selected scope and use prepared read-only access.
A direct `$nico-onboarding` invocation begins the separate guide at Step 1.

Ordinary question requests carry the same concise-answer contract in the picker
and benchmark: up to 180 words of prose plus necessary inventory tables (350 for
an explicit deep dive), with requested facts and material limits preserved.
Rehearse several questions in the same desktop conversation: a CLI prompt does
not exercise the host's picker handoff history. Inspect the complete turn after
the answer; an invented call to the host's `untrusted_input` history marker and
an extra "no question received" response are failures even if the live read passed.
Catalog `skills` overrides select the specific workflow when product names alone
would load unrelated skills. Question text and requested inventory remain unchanged.

The top **Active connection** selector shows the explicit/conversation target,
saved default, or sole saved connection. Switch it to target another saved
deployment; this changes the picker's requests without saving a new default.
When several connections have no default, choose one before sending. A selected
site remains tied to its original connection; other connections start at all sites.
Relaunch Codex after adding or removing saved connections to refresh the list.

Use the [question evaluation suite](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/evals/README.md) for reproducible rehearsals
and the [review rubric](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/evals/review-rubric.md) for answer quality. CLI execution,
browser tests, and actual desktop interaction are separate checks.

## Prepare the live path

For a question-and-answer booth, start with “Use connection NAME for this booth
demo.” Optional connection `presentation` settings can save `mode: booth` and
`site_hardware` labels keyed by Site UUID; see the
[connection contract](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico/references/connections.md). Unlisted sites
remain unknown. These labels describe operator-declared hardware, not API liveness.
During questions, use prepared access and explain failed reads in place. Ask for
maintenance separately when setup or repair is needed. Rehearse follow-ups in one
conversation, including “check that resource again” and a denied health-report read.

Before opening the booth, choose the saved connection, exact site, tenant, Instance
Type or targeted machine, networking, and boot source. Verify the same resources
and permissions that the demonstration will use. Ready machine counts are not a
promise of allocatable capacity: a machine must have the correct associations,
ownership, health, and available allocation. Keep any existing resources selected
for reuse separate from resources created for this demonstration.

Complete [connection setup](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico/references/connections.md)
before rehearsal. Verify metadata and inventory through the saved REST connection
in a fresh subprocess, using its renewable credential source. Verify any configured
LaunchLayer and VMaaS endpoints through their respective REST readers.

Check the actual read path for every prepared question before presenting:

```sh
python3 scripts/dsx_demo.py --connection booth --check-access
```

The command returns per-question coverage and exits nonzero if any required read
is incomplete. It exercises the catalog's inspection topics, including quotas and
VMs, and continues checking other questions after a read failure. It preserves
the original sanitized transport, authentication, or contract error. An empty
result after a failed request is not an empty live inventory. The portable
launcher runs this check inside the desktop sandbox before opening a window;
`--check` runs it without opening the desktop. It does not repair service access
or validate the model's answer quality.

Run an initial snapshot, then diagnose the specific instance once it exists:

```sh
python3 scripts/nico_observe.py snapshot --connection booth --site SITE_UUID \
  --output /tmp/nico-before.json --report /tmp/nico-before.md
python3 scripts/nico_observe.py diagnose --connection booth --instance INSTANCE_UUID \
  --output /tmp/nico-diagnosis.json --report /tmp/nico-diagnosis.md
```

These reports, ordinary questions, and follow-up reads use the same REST readers. Replace the
connection and UUIDs with values obtained from the selected deployment. For unattended access, use an
existing trusted credential source in the saved connection. The helper creates one
`Reader` for the whole run, so it shares the acquired credential instead of starting
a new authentication exchange for every resource.

An environment preflight can run before a launch, but without an exact instance it
remains pending for the launch outcome. Once the instance exists, verify the exact
live path:

```sh
python3 scripts/nico_observe.py preflight --connection booth --site SITE_UUID \
  --network-type FNN --instance INSTANCE_UUID \
  --core-evidence /tmp/nico-core-evidence.json --hardware simulated \
  --output /tmp/nico-preflight.json --report /tmp/nico-preflight.md
```

`--hardware simulated` is an explicit operator declaration. A live REST response
from NICo and simulated hardware are separate facts. The report labels both. A
simulator demonstration can establish NICo resource creation and state convergence;
it cannot establish real OS boot, SSH access, or a running workload.

For an actual physical-boot demonstration, use `--hardware physical --require-boot`.
The boot check needs all of: live observations, operator-declared physical hardware,
the exact instance Ready, phone-home enabled, and complete, timestamped history
with `BootCompleted` after the latest provisioning or reboot started. An older
successful boot does not confirm a later restart. Missing or ambiguous history
keeps boot confirmation pending. A history event on an instance with phone-home disabled does not pass. The
helper does not independently attest the hardware declaration and never claims
workload or SSH verification. If those are part of the demonstration, verify them
separately using the user's selected workload and access.

Use `--network-type ETHERNET_VIRTUALIZER` or `--network-type FLAT` only when that is
the selected deployment's actual networking. The preflight checks the returned
VPC type and the instance's address-space references; FLAT requires `autoNetwork`
with no explicit interfaces. It does not change networking to get a passing result.

### Core FNN evidence

Site `capabilities.nativeNetworking: true` only establishes advertised support.
It does not prove that the actual Core deployment has its FNN configuration. Inspect
that selected site's existing deployment configuration through authorized read
access and record a nonsecret observation. Do not hand a raw Core configuration,
Kubernetes Secret, credential file, or log dump to the helper.

The evidence file has this shape; every example value must be replaced with the
observed deployment and time:

```json
{
  "schemaVersion": 1,
  "source": "live",
  "observedAt": "2026-09-16T12:04:00Z",
  "target": {
    "restBase": "https://nico.example.invalid",
    "organization": "selected-org",
    "apiName": "nico",
    "siteId": "00000000-0000-4000-8000-000000000001"
  },
  "fnnConfigured": true,
  "evidenceRef": "/tmp/sanitized-core-observation.json"
}
```

`evidenceRef` is the absolute path to the sanitized observation backing the claim,
not a secret-bearing source configuration. The helper checks the exact REST base,
organization, API namespace, and site, plus a nonfuture observation no more than
15 minutes old. It reports this as a **supplied scoped observation**, not an
independent Core query. A missing, mismatched, stale, or malformed observation is
pending. A valid observation with `fnnConfigured: false` is an issue. Neither case
can be overridden merely by the site's advertised capability or a Ready VPC.

## Conduct the demonstration

Use the shared [presentation contract](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico/references/response-presentation.md)
throughout the demonstration. Keep the current step, chosen settings, intended
action, observed state, and result readable. Put official documentation
and evidence links in one deduplicated Resources footer in each response. When a
real decision is missing, provide its resource context in that footer immediately
before a concise plain-text question card. Existing authorization and verified
defaults allow progress without asking the presenter to approve them again.

1. Ask Codex to show the current site, observed capacity, and the selected workload
   dependencies. Use the snapshot's timestamps and coverage; explain any missing
   permission or partial collection before making a fleet-wide claim.
2. Ask it to launch the named instance with the already chosen settings and
   authorized scope. Let the operational workflow preserve exact accepted IDs,
   verify each dependency, and resume the same resources if convergence takes time.
   The observation helper itself never submits writes.
3. Show the resulting instance state and dependency evidence. If NICo is still
   converging, say so. For a blocker, show the narrow next diagnostic from the
   finding instead of recreating an instance or restarting a DPU.
4. Take an after snapshot and compare it with the before snapshot:

   ```sh
   python3 scripts/nico_observe.py snapshot --connection booth --site SITE_UUID \
     --output /tmp/nico-after.json --report /tmp/nico-after.md
   python3 scripts/nico_observe.py diff /tmp/nico-before.json /tmp/nico-after.json \
     --output /tmp/nico-changes.json --report /tmp/nico-changes.md
   ```

The same commands serve ordinary operator work: “what changed?”, “why is this
instance not ready?”, and “is the exact site/network/instance ready for my next
step?” Reports are local snapshots and do not need a NICo browser login. They make
no live API requests when opened. Do not publish deployment snapshots remotely
merely to share a preview.

Perform one complete, timed rehearsal in a fresh desktop task using the installed
plugin before relying on a booth flow. Verify automatic progress for authorized
defaults, and separately exercise a required-input card with its preceding Resources
footer and delivered answer. Verify the selected source, actual resource execution,
and final observed state separately.
The plugin's unit tests and CLI installation do not establish these UI outcomes.
If a required input card fails, preserve the run and current question; never infer
an answer. Keep the actual hardware and expected convergence time visible to the
presenter so the short demonstration has an honest endpoint.

Prepare capture controls and the screen layout before the recorded run. Use readable
application text and deliberate views of the current Codex decision and matching
nico-ui resource. Keep detailed evidence in local artifacts, avoid repeated status
narration and unnecessary tool calls, and allow settled results time to be read.
Codex controls its built-in tool activity display; the plugin does not suppress it.
For an edited recording, retain the original capture, record source intervals, and
label omitted waits or speed changes. Resource footage must show actual observed
results, including any blocker that qualifies the claimed outcome.

## Rehearse failure handling without live infrastructure

The explicit fixture mode is for regression tests, rehearsal, or a clearly labeled
fallback. It never loads a saved connection or acquires credentials, and it always
labels output **fixture / synthetic rehearsal**. It must not be presented as a live
NICo result.

```sh
python3 scripts/nico_observe.py preflight \
  --fixture tests/fixtures/observe/ready-instance.json \
  --site 00000000-0000-4000-8000-000000000001 \
  --instance 00000000-0000-4000-8000-000000000002 --network-type FNN \
  --hardware simulated --require-boot \
  --output /tmp/nico-rehearsal.json --report /tmp/nico-rehearsal.md
python3 -m unittest discover -s tests -p test_nico_observe.py -v
```

The rehearsal deliberately remains pending for live observations and physical boot.
Tests also cover partial inventory, failed reads, wrong identity or tenant, missing
dependencies, conflicting machine assignments, interface errors, Pending dependencies,
Ready without boot confirmation, stale Core evidence, and safe snapshot comparison.

## Output and comparison contract

The version-1 JSON contains `kind`, `source`, `observedAt`, `completedAt`, `target`,
selected `resources`, per-read `coverage`, `findings`, `checks`, and `summary`.
Findings retain resource IDs, observed evidence, and a concrete `nextAction`.
No raw API bodies, credentials, boot content, userdata, arbitrary log/status
messages, or signed image URLs are exported. Fields are selected explicitly.
The helper retains partial evidence when a later request fails. Reads are bounded
to 40 distinct resource requests; the underlying client also bounds every request
and pagination sequence. It does not poll or create recurring monitors.

`summary.outcome` is `issues`, `pending`, `observed`, or
`ready-within-checked-scope` for a passing exact preflight. A report with issues or
pending checks still exits successfully: exit status 0 means that an observation
report was produced, not that all infrastructure passed. CLI/file failures exit 1.
`--output` and `--report` write atomic owner-readable files; without `--output`, the
JSON is printed. JSON and Markdown destinations must differ.

Diffs require the same endpoint, API namespace, organization, site/instance scope,
and source mode. They report observed field changes and distinguish
`added-to-scope` / `removed-from-scope` from `newly-observed` / `not-observed` when
coverage is incomplete or only selected details were read. Even absence from a
complete collection is not proof of deletion: visibility or membership can change.
Both snapshots' coverage is retained. Reduced visibility is a reported change even
when the visible resource rows are identical; incomplete evidence keeps the
comparison pending. Zero observed resource changes does not mean nothing changed.
Diffs discard timestamp-only resource changes and do not compare raw response data.

## Between demonstrations

Use `$nico-onboarding-undo` to list live
allocated tenant instances and select one to release. This needs no saved run.
Explain that the selection authorizes termination of that exact Instance while
retaining its tenant capacity, networking, OS, fabric and Machine/type associations.
Opening the list alone does not authorize deletion. Wait for Instance disappearance
and the Machine's Ready/Reset, Unallocated, unassigned state before another launch.

Keep each completed onboarding journal and the separate release record. Start a
new journal for the next demo, walk through all thirteen steps, revalidate and reuse
the existing foundation, and launch a fresh Instance at Step 13. Demonstrating the
creation of every foundation resource again requires a separately requested full
saved-run rollback and its ownership/restoration checks. See the
[undo skill](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico-onboarding-undo/SKILL.md).
