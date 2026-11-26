<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# connect-nico-simulator-fleet

Attach Pod-local simulator routing, bind expected inventory and run upstream Scout only after NICo owns each source interface.

See the [complete factory workflow](https://github.com/NVIDIA/dante/tree/dev/docs/examples/dsx/nico-simulator-factory)
for operator inputs, prerequisites, task ordering, reruns and verification limits.
This task does not establish machine Ready state or OS provisioning.

## Parameters

| Parameter | Default | Meaning |
| --- | --- | --- |
| `dataset_file` | Explicit input or preceding task result | Prepared equipment YAML used by deploy-stratum-sim |
| `name` | `simulator-fleet` | Stable resource owner name |
| `rms_namespace` | `deploy-rms` result | Dedicated RMS namespace, distinct from Core and hardware namespaces |
| `rms_release` | `deploy-rms` result | DANTE-owned Helm release to attach BMC routing to |
| `namespace` | Explicit input or preceding task result | Dedicated Core namespace; system and vmctl namespaces are forbidden |
| `core_deployment` | Explicit input or preceding task result | Dedicated Core Deployment to attach simulator networking to |
| `core_service` | Explicit input or preceding task result | Dedicated Core gRPC Service |
| `core_ca_secret` | Explicit input or preceding task result | Existing Core certificate Secret containing ca.crt |
| `core_config_map` | Explicit input or preceding task result | Core site configuration ConfigMap |
| `site_id` | Explicit input or preceding task result | Registered simulator site UUID |
| `site_agent_config_map` | Explicit input or preceding task result | Site-agent ConfigMap in the Core namespace proving site ownership |
| `protected_namespaces` | Explicit input or preceding task result | Additional namespaces that must not be changed |
| `bmc_network` | `198.18.0.0/20` | Dedicated Pod-local IPv4 BMC prefix |
| `host_network` | `198.19.0.0/20` | Dedicated Pod-local IPv4 Scout source prefix |
| `network_image` | Build task result | Image containing Python and iproute2, built by `build-nico-simulator-images` with `build_fleet_network: true` |
| `scout_image` | Explicit input or preceding task result | Stratum image with persisted Forge credentials and source-interface binding |
| `storage_class` | Explicit input or preceding task result | PVC storage class; empty uses the cluster default |
| `timeout_seconds` | `1800` | Whole enrollment deadline, 1 to 7200 seconds |
| `skip` | `false` | Skip simulator fleet connection |
| `vault_namespace` | `vault` | NICo PKI Vault namespace |
| `vault_pod` | `vault-0` | NICo PKI Vault Pod |
| `vault_token_namespace` | `nico-system` | Namespace containing the operator's Vault token Secret |
| `vault_token_secret` | `nico-vault-token` | Operator-managed Vault token Secret with token key |
| `vault_pki_mount` | `nicoca` | Vault PKI mount for temporary administrative certificates |
| `vault_role` | `nico-cli-client` | Vault role authorized for the dedicated Core |

## Execution

```bash
src/dante/dante --workspace /absolute/path/to/private-workspace execute --workflow deploy
```

Use the complete example's `deploy` workflow so prerequisite task results are
available. The local inventory preparer has a separate `prepare` workflow.
Initial Scout configuration loading uses `timeout_seconds` for both the client
and the owned Scout server so a large fleet is not cut off by the ordinary
short inventory-read timeout. An uncertain submission retains its marker and
is never automatically replayed.

Dry-run mode validates declared inputs and returns a planned result without
remote connections. Local prepared files must exist for downstream tasks that
read them.

## Failure and ownership

The current Core chart may publish both `carbide-api-site-config.toml` and
`nico-api-site-config.toml`. The connector updates both when their complete
contents are identical. Conflicting aliases or unrelated duplicate
`site_explorer` sections stop the workflow before either file is changed.

Errors stop the workflow. Existing resources from another owner or conflicting
identities are refused. No database machine records, cleanup completions, or
healthy/Ready states are injected. Retain the private workspace and task logs
for readback before retrying an uncertain enrollment.
