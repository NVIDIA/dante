<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Per-tenant instance quotas

LaunchLayer Tenant Management stores a tenant's `max_instance_grant` array.
Each grant has `instance_types` and `max_allocated`: one shared ceiling across
all types in that grant, not a separate allowance for each type. The tenant must
also be enabled. These grants are separate from NICo provider capacity allocations.

To change limits, read the tenant, preserve the pools you want to keep, replace
the complete grant array with the intended values, then read back and verify.
Omitting a grant from the replacement removes it. Configured ceilings do not
report current use or remaining headroom. An ordinary explanation needs no exact
request body or unrelated defaults/catalog inventory.

`nico_read.py --connection NAME inspect quotas` returns current tenants including
enabled/status and every grant's limit and covered types. Preserve the service's
saved deployment/tenant scope and explicit coverage; the NICo org is separate.

For explicitly requested REST commands, use the bundled
[Tenant Management contract](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/skills/launchlayer/references/openapi/tenant-mgmt.openapi.yaml) and its
[schema provenance](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/ui/dsx-codex-plugin/docs/api-schema-provenance.json). Source/served
labels describe a schema's origin, not current service health or availability.
