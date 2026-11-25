<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# destroy-qwen

Remove the owned Qwen InferenceEndpoint first, allowing its Pylon transport to drain, then remove its Service and EndpointSlice and stop/remove the serving container. Set `confirm: true` explicitly.

The NVCF gateway, operator, namespace, other model registrations, runtime image, and downloaded model/compilation caches remain. Ownership and recorded cluster identity are checked before mutations. A repeated destroy succeeds when Qwen is already absent, including when the model namespace was previously removed.

## Parameters

| Parameter | Default | Description |
| --- | --- | --- |
| `skip` | `false` | Skip this task. |
| `state_dir` | `/var/tmp/dante-qwen` | Canonical lifecycle directory on the SSH host. |
| `instance` | `dante-qwen` | Name and ownership identity for the Qwen container and Kubernetes resources. |
| `timeout_seconds` | `1200` | Overall remote operation deadline in seconds. |
| `namespace` | `dante-nvcf-models` | Namespace holding the Qwen model registration. |
| `confirm` | `false` | Confirm removal of the owned Qwen registration and container; retain model cache. |

## Results

`executed`, `operation`, `instance`, `state_dir`, and `model_name` (deploy). Dry-run validates inputs and records intent without SSH execution, downloads, or mutations.

## Example

Copy [dante-qwen.yaml](https://github.com/NVIDIA/dante/blob/main/orchestration/docs/examples/nvcf/dante-qwen.yaml) to your workspace and fill in the SSH address, key path, private backend IPv4 address, and GPU UUID/device. Keep the same state directory and instance across the three tasks. The example enables the Visualizer and sets `global.block_on_exit: always`.

```bash
dante execute --workspace /path/to/workspace --config dante-qwen.yaml --workflow destroy
```

For dry-run validation, set `global.exec_mode: dry-run` and `tofu.iac_directory` to the absolute DANTE `iac` directory. Keep the Visualizer enabled. For a Docker-hosted controller, publish its configured Visualizer port, for example `-p 127.0.0.1:8888:8888`.
