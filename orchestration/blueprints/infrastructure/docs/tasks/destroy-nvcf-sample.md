<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# destroy-nvcf-sample

Remove this sample's InferenceEndpoint, Helm releases, and three dedicated namespaces from the existing MicroK8s cluster. Set `confirm: true` explicitly.

Before the first deletion, the client validates ownership labels on every existing sample namespace and checks the recorded cluster identity. A foreign namespace or different cluster fails closed. Cleanup also handles partially completed deploys and repeated destroy calls.

The MicroK8s installation, unrelated namespaces and workloads, external vLLM server, downloaded model, imported images, and build cache are retained. The shared `InferenceEndpoint` CRD is also retained; it is never deleted by this task. Runtime credentials and kubeconfig are removed after successful cleanup.

## Parameters

| Parameter | Default | Description |
| --- | --- | --- |
| `skip` | `false` | Skip this task. |
| `state_dir` | `/var/tmp/dante-nvcf-sample` | Absolute, canonical lifecycle directory **on the SSH host**. Use the same value across all three tasks. Credentials are stored here with owner-only permissions. |
| `instance` | `dante-nvcf` | Ownership identity and prefix for the dedicated `-stack`, `-operator`, and `-models` namespaces; a DNS label up to 40 characters. |
| `confirm` | `false` | Must be true to execute or plan cleanup. |
| `timeout_seconds` | `600` | Overall deletion deadline, including namespace termination. |

## Results

`executed`, `operation`, `instance`, and `state_dir`. A successful no-op when the owned namespaces are already absent is reported as completed. Dry-run never claims execution.

## Example

Copy [`dante-nvcf-sample.yaml`](https://github.com/NVIDIA/dante/blob/main/orchestration/docs/examples/nvcf/dante-nvcf-sample.yaml) into your workspace, fill in `ssh`. The build task downloads source and prepares its build tools automatically. Stable runtime settings belong in YAML:

```yaml
global:
  environment: microk8s
  block_on_exit: always
  visualizer:
    enabled: true
    host: 0.0.0.0
    port: 8888
```

Run the selected workflow:

```bash
dante execute --workspace /path/to/workspace --config dante-nvcf-sample.yaml --workflow destroy
```

For dry-run validation, set `global.exec_mode: dry-run` and `tofu.iac_directory` to the absolute DANTE `iac` directory in a validation copy; keep `block_on_exit: always` and the Visualizer enabled. No SSH command, build, or cluster mutation executes in dry-run. Docker workflows must publish the configured Visualizer port, for example `-p 127.0.0.1:8888:8888`.
