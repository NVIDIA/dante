<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Read the connected deployment

Resolve the plugin root two levels above `skills/<name>`. Run `python3 <root>/scripts/nico_connections.py list --brief` if the target is unresolved. Select the explicit/conversation connection, otherwise the saved default or sole record; ask if ambiguous. Pass `--connection NAME` on every read. Reuse prepared access; report failures without repair during booth questions. Keep credentials private.

For every connected question and follow-up, read the relevant current resources with the bundled readers. NICo context uses `nico_read.py`; LaunchLayer/VMaaS state uses its own reader and saved services. A Site read supplies context, not evidence about VMs or firmware. Explicit offline questions need no live reads. Match site filters to supported query parameters; preserve independent service tenant/deployment scope.

```sh
python3 <root>/scripts/nico_read.py --connection NAME rest site --all --compact --output /absolute/task-output/sites.json
python3 <root>/scripts/nico_read.py --connection NAME rest machine --all --query '{"siteId":"SITE_ID"}' --compact --output /absolute/task-output/machines.json
python3 <root>/scripts/launchlayer_read.py --connection NAME --service settings --path /v1/settings/instance-types --all --compact --output /absolute/task-output/types.json
python3 <root>/scripts/vmaas_read.py --connection NAME --service compute-provisioning --path /v1/virtual-instances --all --compact --output /absolute/task-output/vms.json
```

`--compact` requires a new `--output` path for full sanitized evidence. It prints selected fields and at most ten records, with omission metadata. Use `--fields id,name,status,siteId` or dotted field paths for relevant facts, and `--limit` for displayed rows. Inspect needed fields from the saved JSON when the preview omits them; do not dump the whole file. Counts cover collected records, not necessarily complete inventory. `complete` describes collection coverage independently of the preview. For “all” questions, inspect all requested rows/fields before answering.

Use `--all` for collections. Find supported service routes with `--list-paths --service NAME`; inspect only needed schema sections. Read [UI routes](ui-links.md) once when composing links.

For **Show me the REST API calls**, match the original question and scope, refresh its relevant reads, and give one short Bash/curl block derived from recorded `requests`: actual methods, paths, filters, pages and outcomes. Placeholder base URLs/TOKEN are sufficient. Omit login/setup; do not execute the curl examples. Label failed requests and verified REST equivalents; RMS gRPC has no implied REST equivalent. If no matching prior answer exists, answer the original question using live reads first. Finish with documentation and nico-ui **Resources**.
