<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# prepare-nico-simulator-site

Create an isolated Core, PostgreSQL database, site pairing and Flow service on an existing DANTE NICo platform.

See the [complete factory workflow](https://github.com/NVIDIA/dante/tree/dev/docs/examples/dsx/nico-simulator-factory)
for operator inputs, prerequisites, task ordering, reruns and verification limits.
This task does not establish machine Ready state or OS provisioning.

## Parameters

| Parameter | Default | Meaning |
| --- | --- | --- |
| `chart_registry` | `global.chart_registry` | OCI cache settings for remote chart references; explicit local chart paths use the supplied source |
| `image_pull_secrets` | None | Registry Secret names copied from `base_core_namespace` into the owned Core and Flow namespaces |
| `name` | Explicit input or preceding task result | Stable deployment owner and dedicated Core namespace |
| `site_id` | Explicit input or preceding task result | Site UUID returned by register-nico-simulator-site |
| `site_name` | Explicit input or preceding task result | Name of the separate simulator site |
| `core_chart` | Explicit input or preceding task result | Remote NICo Core Helm chart path |
| `agent_chart` | Explicit input or preceding task result | Remote NICo site-agent Helm chart path |
| `flow_chart` | Explicit input or preceding task result | Remote NICo Flow Helm chart path |
| `core_repository` | Explicit input or preceding task result | Operator-published NICo Core image repository |
| `core_tag` | Explicit input or preceding task result | Pinned Core image tag or tag@sha256 digest |
| `agent_repository` | Explicit input or preceding task result | NICo site-agent image repository prefix |
| `agent_tag` | Explicit input or preceding task result | Pinned site-agent image tag |
| `flow_repository` | Explicit input or preceding task result | Operator-published Flow image repository |
| `flow_tag` | Explicit input or preceding task result | Pinned Flow image tag |
| `rms_address` | `deploy-rms.endpoint` result | Dedicated RMS HTTP endpoint; an explicit address takes precedence |
| `base_core_namespace` | `nico-system` | Existing DANTE platform namespace supplying Vault trust and operator token |
| `database_namespace` | `postgres` | Namespace with the Zalando PostgreSQL operator |
| `database_storage_class` | Explicit input or preceding task result | PostgreSQL volume storage class; empty uses the default |
| `rest_namespace` | `nico-rest` | Existing NICo REST site-manager namespace |
| `temporal_namespace` | `temporal` | Existing Temporal installation namespace |
| `certificate_issuer` | `vault-nico-issuer` | Existing cert-manager ClusterIssuer trusted by Core and Temporal |
| `bmc_network` | `198.18.0.0/20` | Pod-local simulated BMC prefix |
| `host_network` | `198.19.0.0/20` | Pod-local simulated host prefix |
| `timeout_seconds` | `900` | Bootstrap deadline, 1 to 3600 seconds |
| `skip` | `false` | Skip isolated simulator site preparation |

## Execution

```bash
src/dante/dante --workspace /absolute/path/to/private-workspace execute --workflow deploy
```

Use the complete example's `deploy` workflow so prerequisite task results are
available. The local inventory preparer has a separate `prepare` workflow.
Dry-run mode validates declared inputs and returns a planned result without
remote connections. Local prepared files must exist for downstream tasks that
read them.

The required `core_chart`, `agent_chart`, and `flow_chart` settings are explicit chart selections. Local paths remain source overrides and are not replaced by registry charts. Remote chart references use the inherited chart cache; configure a per-chart version when the reference does not provide one. For ordinary `deploy-nico` workflows, configure source chart selection on `prepare-nico-lab-config.chart_registry` before site values are generated; later release stages retain that prepared chart tree.

## Failure and ownership

Errors stop the workflow. Existing resources from another owner or conflicting
identities are refused. No database machine records, cleanup completions, or
healthy/Ready states are injected. Retain the private workspace and task logs
for readback before retrying an uncertain enrollment.
