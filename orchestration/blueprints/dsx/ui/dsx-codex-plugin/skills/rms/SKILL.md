---
name: rms
description: Answer questions about NVIDIA Rack Management Service (RMS), including rack power, firmware, inventory, switch operations, configuration, and its documented API contracts. Use for DSX RMS documentation and troubleshooting; NICo provisioning belongs to the nico skills.
---

<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# RMS

## Ordinary connected questions

For firmware maintenance and occupied machines, resolve `PLUGIN_ROOT` two directories above
this skill and run the selected saved connection directly:

```sh
python3 "$PLUGIN_ROOT/scripts/nico_read.py" --connection NAME inspect maintenance
```

Omit `--connection NAME` only to use the saved default/sole connection. Add
`--site 'EXACT NAME OR UUID'` for selected NICo site scope; service inventory keeps
its own saved scope. This command composes the bounded product REST readers and
returns the needed live data, coverage, curated workflow and source references.
The report joins NICo machines, instances and tenants for workload impact and
includes the firmware workflow. Present those requested relationships after the
workflow. Coordinate and drain affected tenant workloads before maintenance.

Answer from this report. Its workflow covers the ordinary question; don't load
schemas or other references to repeat it. One targeted follow-up phase is justified
only for a missing requested fact or an actual failure. Reuse successful reads;
don't fetch CLI help, script source, connection settings or unrelated service lists.

Answer first in short bullets with inline public documentation links; finish with
minimal Live data. Use at most 180 prose words plus requested table rows. No local
Markdown citations, separate limitations or repeated data. Qualify uncertainty in
the relevant fact. Helper mechanics, endpoints and payloads belong only in requested
technical/API detail. Follow the shared
[response guidance](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/nico/references/response-presentation.md).

## More detailed or operational requests

If the user asks for installed firmware or active RMS jobs, those are unavailable
through the bundled reader; qualify that requested fact. A maintenance plan needs
its own disruption assessment before calling any candidate safe.

[Firmware workflow](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/rms/references/firmware.md); for exact RPCs and jobs read [firmware API details](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/rms/references/firmware-api.md).
For architecture, integrations, other operations or deeper diagnostics, use the
[product/source guide](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/rms/references/product-guide.md). Treat schema snapshots as
contracts with provenance, not observations of the current deployment. Preserve
product boundaries and independent service scopes. Teaching or inspecting does
not authorize resource creation, hardware changes, identity setup or repairs.
