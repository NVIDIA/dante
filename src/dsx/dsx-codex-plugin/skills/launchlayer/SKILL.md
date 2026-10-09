---
name: launchlayer
description: Answer questions about NVIDIA DSX LaunchLayer (Launch Layer), its documented integrations, and its relationship to NICo and VMaaS. Use for LaunchLayer architecture, workflow, REST API, OpenAPI schema, and live service inspection questions.
---

<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# LaunchLayer

## Ordinary connected questions

For tenant quotas, resolve `PLUGIN_ROOT` two directories above
this skill and run the selected saved connection directly:

```sh
python3 "$PLUGIN_ROOT/scripts/nico_read.py" --connection NAME inspect quotas
```

Omit `--connection NAME` only to use the saved default/sole connection. Add
`--site 'EXACT NAME OR UUID'` for selected NICo site scope; service inventory keeps
its own saved scope. This command composes the bounded product REST readers and
returns the needed live data, coverage, curated workflow and source references.
For NICo bare-metal types/readiness by site use `inspect capacity`; for VM launch
and virtual instances use `inspect vms`. For current LaunchLayer compute requests,
use `launchlayer_read.py --connection NAME --service compute-api --path /v1/requests --all --summary`.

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

[Quota workflow](references/quotas.md); for exact REST commands read the selected [API schema](references/api.md).
For architecture, integrations, other operations or deeper diagnostics, use the
[product/source guide](references/product-guide.md). Treat schema snapshots as
contracts with provenance, not observations of the current deployment. Preserve
product boundaries and independent service scopes. Teaching or inspecting does
not authorize resource creation, hardware changes, identity setup or repairs.
