---
name: nico-onboarding-undo
description: Preview, execute, and resume rollback of a saved NICo onboarding run to prepare another booth demo, preserving pre-existing resources. Use for onboarding undo, rollback, or demo reset; not cluster destruction or plugin disconnection.
---

<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Undo onboarding

Resolve `PLUGIN_ROOT` two levels above this file. Read
[rollback execution](references/execution.md), then resolve the selected saved
run under `~/.local/state/nico/onboarding/` or the user-supplied path. Match its
connection, endpoint, provider/tenant organizations, and Site UUID. Use the run
already selected in this conversation; ask which run only when ambiguous. Never
choose a run merely because it is newest or its names resemble demo resources.

First run the bundled read-only preview:

```sh
python3 "$PLUGIN_ROOT/scripts/nico_undo.py" plan --run /absolute/path/to/run.json
```

Explain the concrete deletions, associations to remove, resources to preserve,
and any limits preventing restoration. An explicit request to reset this selected
run authorizes those proven run-owned inverses; proceed after the preview when
that scope is already clear. A preview request, picker selection, or authorization
to create infrastructure alone does not authorize deletion. Collect only missing
scope or authorization, using the shared
[interaction guidance](../nico/references/interactive-prompts.md).

Before deleting, inspect current dependents through deployment-matched REST
contracts and complete inventory in the relevant provider and tenant contexts.
Stop on unrecorded consumers, changed ownership/settings, incomplete coverage,
or unresolved writes. Preserve reused resources, even when deleting them would
make cleanup easier. Names, step completion, and `Ready` do not prove ownership.

Execute one supported inverse at a time, following the helper's order. Check
until the resource is absent or the prior association is restored before deleting
its prerequisites. API acceptance and `Deleting` are pending. Resume interrupted
undo with `check`; never blindly resend an uncertain DELETE. Keep the run journal
and use bounded checks with meaningful progress updates. Do not start another
onboarding run against the same capacity while release is pending.

The helper covers acknowledged creations, captured unassociated-machine baselines,
and allocation-derived tenant blocks. Legacy external records need evidence-based
ownership reconstruction; retain unknown resources and report the blocker. A new
Expected Machine/discovery or acceptance of a pre-existing tenant invitation has
no automatic inverse here. Explain that limit before a repeatable demo creates
such state; use already discovered hardware and Ready tenant relationships as the
repeatable baseline. Do not claim a partial cleanup restored the full baseline.
There is no database wipe, Site/Machine deletion, trust reset, image rollback,
firmware change, or force/cascade deletion in this workflow.

Finish only after run-owned resources are gone, recorded derived resources have
converged, reused resources pass their gates, and released machines are Ready/Reset
and unassigned. Report remaining blockers honestly. Preserve the completed journal
as evidence and initialize a **new** journal for the next
[onboarding run](../nico-onboarding/SKILL.md); never erase the old run to reuse it.
An infrastructure reset does not restore guest disks or erase audit/history records.

Follow [response presentation](../nico/references/response-presentation.md) and
[object links](../nico/references/ui-links.md). Explain results without shell
commands unless requested, with the run and relevant resource links in Resources.
