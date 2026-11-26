<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Inspect, diagnose, and explain changes

Use the bundled REST reader for direct questions and follow-up reads. Use the
observer when a reproducible baseline, snapshot, or comparison is useful; it uses
the same reader. Resolve the plugin root and connection
through [connections](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico/references/connections.md). A saved default or explicit connection
avoids repeating setup; an ambiguous target still needs the user's choice.

```sh
python3 <plugin-root>/scripts/nico_observe.py snapshot --connection lab --site SITE_ID --output /user/state/nico/before.json --report /user/state/nico/before.md
python3 <plugin-root>/scripts/nico_observe.py diagnose --connection lab --instance INSTANCE_ID --output /user/state/nico/instance.json --report /user/state/nico/instance.md
python3 <plugin-root>/scripts/nico_observe.py diff /user/state/nico/before.json /user/state/nico/after.json --report /user/state/nico/changes.md
```

Replace paths and IDs with resolved values. These operations are observational.
Snapshots preserve target, observation time, source, coverage, findings, and
resource evidence. They are local evidence files, not live dashboards or proof of
permissions beyond the operations observed. Use protected user-owned storage outside
the installed plugin; do not publish cluster data to make a report link.

For booth preparation or a requested readiness check, use the observer's `preflight`
command described in [demo guidance](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/docs/demo.md). REST capability flags
do not establish Core configuration or boot readiness. Missing evidence remains
pending. `--fixture` explicitly labels a network-free rehearsal; never describe its
results as live state.
Inspect `summary.outcome` and the individual checks. Exit status 0 means a report
was generated, including a report with issues or pending evidence; it does not
mean infrastructure is healthy. A live API source and simulated hardware are
separate facts, both of which must remain visible in a demonstration.

## A consistent evidence view

Use this view for requested health reports, investigations, and before/after
comparisons. For how-to answers, follow [response presentation](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico/references/response-presentation.md)
and integrate only relevant live examples. Lead with the answer, then include
only the evidence needed to assess it:

1. **Scope:** connection, organization/site, observation time, and live or fixture source.
2. **Observed state:** compact counts or a resource's current state; include coverage
   limits, failed reads, and missing evidence.
3. **Explanation:** affected resources, relevant dependency/status-history findings,
   and practical impact. Separate confirmed observations from possible causes.
   Keep detailed IDs, schemas, and logs in artifacts unless needed to identify the
   issue or requested by the user. Show commands only when explicitly requested.
4. **Next action:** the narrowest useful diagnostic or authorized workflow.

Put relevant official guide/API and existing local snapshot/run-record links in
one deduplicated bottom **Resources** list. Do not repeat links inline or in
question cards. Ordinary questions need no evidence file; reader stdout suffices.

For before/after comparisons, distinguish observed changes from causation. If a
collection was incomplete, absence from the snapshot does not prove deletion.
Read comparison coverage as well as resource changes: a pending comparison can
have zero observed resource changes while visibility has become incomplete.
For provisioning, show accepted, converging, verified, and blocked states separately;
Instance Ready and confirmed OS boot remain different claims.
Boot confirmation must belong to the latest provisioning/reboot lifecycle; a
historical `BootCompleted` event by itself does not establish current boot success.

Do not produce a full report for a one-value query. Let Codex explain the evidence
and pursue relevant follow-up reads; the observer provides a baseline, not an
exhaustive diagnosis or permission to change infrastructure.
Report material blockers and meaningful changes promptly. During a long wait,
explain the active gate or next check instead of repeating “still checking”; retain
individual polling observations in the evidence artifact.
