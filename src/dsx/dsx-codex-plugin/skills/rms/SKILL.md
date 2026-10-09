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
includes the firmware workflow. No live RMS firmware/job reader is bundled. NICo
Ready/empty machines are potential maintenance candidates, not proof of safe or
nondisruptive firmware work. Coordinate and drain occupied tenant workloads first.

Answer from this report. Its workflow covers the ordinary question; don't load
schemas or other references to repeat it. One targeted follow-up phase is justified
only for a missing requested fact or an actual failure. Reuse successful reads;
don't fetch CLI help, script source, connection settings or unrelated service lists.

Use 150–250 words plus a compact table. Lead with the live finding and explain the
product workflow briefly. Helper mechanics, endpoint paths, RPC names and payloads
belong only in requested technical/API detail. Include material coverage limits
once and use the supplied source as a clickable Markdown link. Follow the shared
[response guidance](../nico/references/response-presentation.md).

## More detailed or operational requests

[Firmware workflow](references/firmware.md); for exact RPCs and jobs read [firmware API details](references/firmware-api.md).
For architecture, integrations, other operations or deeper diagnostics, use the
[product/source guide](references/product-guide.md). Treat schema snapshots as
contracts with provenance, not observations of the current deployment. Preserve
product boundaries and independent service scopes. Teaching or inspecting does
not authorize resource creation, hardware changes, identity setup or repairs.
