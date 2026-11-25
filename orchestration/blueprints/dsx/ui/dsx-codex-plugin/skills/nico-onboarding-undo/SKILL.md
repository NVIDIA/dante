---
name: nico-onboarding-undo
description: List allocated NICo tenant instances and release a selected instance for another onboarding demo, preserving tenant capacity and networking. Use for undo, unallocate, or demo reset; full saved-run rollback is available only when explicitly requested.
---

<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Release an instance for another demo

The default undo releases **one selected tenant Instance** while retaining the
foundation for the next launch. It requires live inventory, not an onboarding run
or proof that the plugin created the Instance. NICo implements this with
`DELETE /instance/{id}` (termination); there is no separate unregister operation.
Deleting the Instance ends its workload. Preserve the tenant's compute/network
Allocations, VPC, address space, OS, fabric, Machine/type associations, discovered
hardware, and tenant relationship.

Resolve `PLUGIN_ROOT` two levels above this file and read
[instance release execution](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico-onboarding-undo/references/instance-release.md). Resolve the selected
[saved connection](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico/references/connections.md) and optional Site/Tenant
scope. Then run the bundled live list:

```sh
python3 "$PLUGIN_ROOT/scripts/nico_instance_release.py" list --connection NAME
```

Pass `--site` and `--tenant` only for selected filters. Show a concise table of
visible allocated tenant instances: name, ID, tenant, Site, status, and Machine.
Label unplaced or terminating rows as unavailable/pending. If none are selectable,
explain that result; do not create or repair resources. Report incomplete or denied
inventory as a coverage limit, not an empty environment. Connection-wide results
may span tenants and Sites; never infer that an administrator sees every tenant.

Let the user select one instance through the shared
[interaction guidance](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico/references/interactive-prompts.md), preserving an
already selected exact ID. Before the question, explain that release terminates
that instance and keeps the shared foundation for reuse. A card asking **which
instance to release** can collect the selection and authorization together; make
its effect explicit and include a cancel choice. Merely opening undo, displaying a
list, previewing, or selecting an item in a browse-only picker does not authorize
DELETE. Preserve existing explicit release authorization and do not reconfirm it.
Never pick the newest instance or the sole instance automatically.

Use the helper to plan the selected ID into a new local release record, revalidate
its identity and Machine assignment, apply the one authorized DELETE, then check
until the Instance is absent and the Machine is Ready/Reset with explicit null
instance and tenant assignments in REST. This is the unallocated gate; see the
execution reference for optional assignment fields. Accepted deletion and
Terminating are pending. An uncertain
write resumes with `check`, never another DELETE. Do not launch on capacity while
release is pending. Missing provider visibility leaves Machine release unverified.

After release, revalidate retained prerequisites through the ordered
[onboarding guide](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico-onboarding/SKILL.md). Keep old journals and create a new
journal for another run. A full demonstration still visits Steps 1–13, recording
Steps 1–12 as reused when their gates pass and creating a fresh Instance at Step
13. This repeats the walkthrough and launch; it does not repeat creation of the
foundation or guarantee preservation of the terminated guest's disks. Starting a
new provisioning run still follows the user's scope and authorization.

For an **explicit full rollback of a saved run's resources**, read
[full rollback execution](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico-onboarding-undo/references/execution.md) and use `nico_undo.py`. Do not
enter that workflow for an ordinary undo/reset request or as a fallback when
instance release is blocked. Resolve the exact run and preview its proven inverses
before any broader deletion. Preserve its ownership and irreversible-step limits.

Follow [response presentation](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico/references/response-presentation.md). Include
the release record and official API documentation in Resources. Explain the
result without shell commands unless requested.
