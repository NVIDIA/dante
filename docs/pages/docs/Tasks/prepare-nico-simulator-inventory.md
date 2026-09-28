<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# prepare-nico-simulator-inventory

Prepare matching simulator identities, boot NICs and a private expected-inventory manifest before deployment.

See the [complete factory workflow](https://github.com/NVIDIA/dante/tree/dev/docs/examples/dsx/nico-simulator-factory)
for operator inputs, prerequisites, task ordering, reruns and verification limits.
This task does not establish machine Ready state or OS provisioning.

## Parameters

| Parameter | Default | Meaning |
| --- | --- | --- |
| `dataset_file` | Explicit input or preceding task result | Operator-supplied Stratum equipment YAML inside the workspace |
| `output_dataset` | `factory-equipment.yaml` | Prepared workspace equipment file |
| `output_inventory` | `factory-expected.json` | Prepared private expected-inventory file |
| `racks` | Explicit input or preceding task result | Rack labels to enroll; defaults to all racks |
| `bmc_network` | `198.18.0.0/20` | Dedicated simulated BMC IPv4 prefix |
| `host_network` | `198.19.0.0/20` | Dedicated simulated Scout source prefix |
| `bmc_username` | Explicit input or preceding task result | Factory username supported by the selected Stratum image |
| `bmc_password` | Explicit input or preceding task result | Factory password supported by the selected Stratum image |
| `nvos_username` | Explicit input or preceding task result | Switch OS factory username |
| `nvos_password` | Explicit input or preceding task result | Switch OS factory password |
| `skip` | `false` | Skip simulator inventory preparation |

## Execution

```bash
src/dante/dante --workspace /absolute/path/to/private-workspace execute --workflow deploy
```

Use the complete example's `deploy` workflow so prerequisite task results are
available. The local inventory preparer has a separate `prepare` workflow.
Dry-run mode validates declared inputs and returns a planned result without
remote connections. Local prepared files must exist for downstream tasks that
read them.

## Failure and ownership

Errors stop the workflow. Existing resources from another owner or conflicting
identities are refused. No database machine records, cleanup completions, or
healthy/Ready states are injected. Retain the private workspace and task logs
for readback before retrying an uncertain enrollment.
