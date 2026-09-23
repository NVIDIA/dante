<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Destroy RMS

`destroy-rms` removes the named RMS Deployment, Service, and ConfigMap from a
MicroK8s namespace. It leaves the namespace, remote source checkout, and
registry image intact. Run `destroy-rms-tests` first to remove a test Job that
may still use RMS.

## Example

```yaml
tasks:
  destroy-rms-tests:
    namespace: rms-tests
  destroy-rms:
    namespace: rms
    deployment_name: rms

workflows:
  destroy:
    - destroy-rms-tests
    - destroy-rms
```

```bash
dante execute --workspace /absolute/path/to/workspace \
  --config dante.yaml --workflow destroy
```

## Parameters

| Parameter | Default | Description |
| --- | --- | --- |
| `skip` | `false` | Skip RMS deployment cleanup. |
| `namespace` | `rms` | Namespace containing the RMS resources. |
| `deployment_name` | `rms` | Deployment, Service, and ConfigMap name. |

The task result records whether cleanup ran and succeeded. Missing named
resources are treated as already removed.
