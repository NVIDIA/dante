---
name: vmaas
description: Answer NVIDIA DSX VMaaS (Virtual Machine as a Service) questions about VM lifecycle, virtualization, networking, readiness, REST APIs, OpenAPI schemas, and live service inspection. Use for DSX VM service guidance; distinguish this from Red Hat Vulnerability Metadata as a Service.
---

<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# VMaaS

## Ordinary connected questions

For virtual-machine launch and inventory, resolve `PLUGIN_ROOT` two directories above
this skill and run the selected saved connection directly:

```sh
python3 "$PLUGIN_ROOT/scripts/nico_read.py" --connection NAME inspect vms
```

Omit `--connection NAME` only to use the saved default/sole connection. Add
`--site 'EXACT NAME OR UUID'` for selected NICo site scope; service inventory keeps
its own saved scope. This command composes the bounded product REST readers and
returns the needed live data, coverage, curated workflow and source references.
The report reads actual virtual instances, images and VM type settings. It retains
instance types, provisioning phase and readiness conditions for every displayed VM.
Empty successful collections are current service evidence, not proof that a service
is absent or provisioning works. Configured types alone do not establish readiness.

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

[VM lifecycle](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/vmaas/references/vm-lifecycle.md); for exact REST commands read the selected [API schema](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/vmaas/references/api.md).
For architecture, integrations, other operations or deeper diagnostics, use the
[product/source guide](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/vmaas/references/product-guide.md). Treat schema snapshots as
contracts with provenance, not observations of the current deployment. Preserve
product boundaries and independent service scopes. Teaching or inspecting does
not authorize resource creation, hardware changes, identity setup or repairs.
