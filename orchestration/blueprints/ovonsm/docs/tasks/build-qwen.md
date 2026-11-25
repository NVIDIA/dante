<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# build-qwen

Prepare the pinned vLLM container and Qwen3.8-27B-FP8 weights on the SSH host. This task pulls the runtime image and runs Hugging Face snapshot download inside it, with no GPU allocation. Existing model files are reused. The pinned image and model commit are recorded in the remote build manifest.

The host needs Docker, network access to the public image/model repositories, and sufficient disk space for the runtime and roughly 29 GB of model weights. Python 3.11+ drives the lifecycle. No host vLLM or Hugging Face installation is needed. Private/gated-model authentication is not supported. The default runtime was tested on Linux ARM64.

An existing unlabelled Qwen container is not adopted or removed automatically. Stop it before deploying the managed instance if it occupies the selected GPU or listen port.

## Parameters

| Parameter | Default | Description |
| --- | --- | --- |
| `skip` | `false` | Skip this task. |
| `state_dir` | `/var/tmp/dante-qwen` | Canonical lifecycle directory on the SSH host. |
| `instance` | `dante-qwen` | Name and ownership identity for the Qwen container and Kubernetes resources. |
| `timeout_seconds` | `7200` | Overall remote operation deadline in seconds. |
| `image` | `vllm/vllm-openai@sha256:8a69ffad015f138d7170c4ddc429e230a3bc1c1719f67e14324749df200a4b90` | Pinned vLLM runtime image. |
| `model` | `Qwen/Qwen3.8-27B-FP8` | Hugging Face model repository. |
| `revision` | `017b9c7af6b5689d5dd426a76e0bc077eb5ca20a` | Immutable Hugging Face model commit. |
| `cache_dir` | empty | Existing absolute Hugging Face cache root; empty uses state_dir/huggingface. |

## Results

`executed`, `operation`, `instance`, `state_dir`, and `model_name` (deploy). Dry-run validates inputs and records intent without SSH execution, downloads, or mutations.

## Example

Copy [dante-qwen.yaml](https://github.com/NVIDIA/dante/blob/main/orchestration/docs/examples/nvcf/dante-qwen.yaml) to your workspace and fill in the SSH address, key path, private backend IPv4 address, and GPU UUID/device. Keep the same state directory and instance across the three tasks. The example enables the Visualizer and sets `global.block_on_exit: always`.

```bash
dante execute --workspace /path/to/workspace --config dante-qwen.yaml --workflow build
```

For dry-run validation, set `global.exec_mode: dry-run` and `tofu.iac_directory` to the absolute DANTE `iac` directory. Keep the Visualizer enabled. For a Docker-hosted controller, publish its configured Visualizer port, for example `-p 127.0.0.1:8888:8888`.
