<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# deploy-qwen

Start the Qwen container prepared by `build-qwen`, then publish its model through the existing NVCF gateway. The task selects a GPU by UUID, confirms its device node, starts vLLM, verifies the advertised model ID and context length, and creates an owned Service, EndpointSlice, and InferenceEndpoint. It waits for Ready, TransportReady, and Registered.

Deploy the NVCF gateway and Pylon Operator first. The configured namespace must exist and be watched by the operator. The host needs the NVIDIA container runtime and a supported GPU. The default one-million-token configuration was tested on an RTX PRO 6000 Blackwell with 96 GB VRAM; it uses FP8 KV cache, YaRN factor 4, one sequence, and language-only serving.

The container uses host networking and binds its unauthenticated backend to `backend_address:backend_port`; choose a private host address reachable from Kubernetes pods. NVCF clients use the gateway's authenticated HTTPS endpoint. The task does not publish the backend on localhost. Repeating deploy preserves an identical managed container; changed serving settings replace it. Unowned containers or Kubernetes resources with conflicting names are rejected.

Qwen is added alongside `test-model`. It does not replace that sample or reinstall the gateway. The default model ID is `qwen3.8-27b`.

## Parameters

| Parameter | Default | Description |
| --- | --- | --- |
| `skip` | `false` | Skip this task. |
| `state_dir` | `/var/tmp/dante-qwen` | Canonical lifecycle directory on the SSH host. |
| `instance` | `dante-qwen` | Name and ownership identity for the Qwen container and Kubernetes resources. |
| `timeout_seconds` | `1200` | Overall remote operation deadline in seconds. |
| `namespace` | `dante-nvcf-models` | Existing model namespace watched by Pylon Operator. |
| `model_name` | `qwen3.8-27b` | OpenAI model ID advertised through NVCF. |
| `backend_address` | empty | IPv4 address on the SSH host reachable from MicroK8s pods; vLLM binds here. |
| `backend_port` | `8000` | vLLM listen port. |
| `gpu_uuid` | empty | UUID of the NVIDIA GPU used for inference. |
| `gpu_device` | `/dev/nvidia0` | Device node corresponding to gpu_uuid. |
| `max_model_len` | `1000000` | Maximum context length, up to 1000000 tokens. |

## Results

`executed`, `operation`, `instance`, `state_dir`, and `model_name` (deploy). Dry-run validates inputs and records intent without SSH execution, downloads, or mutations.

## Example

Copy [dante-qwen.yaml](https://github.com/NVIDIA/dante/blob/main/orchestration/docs/examples/nvcf/dante-qwen.yaml) to your workspace and fill in the SSH address, key path, private backend IPv4 address, and GPU UUID/device. Keep the same state directory and instance across the three tasks. The example enables the Visualizer and sets `global.block_on_exit: always`.

```bash
dante execute --workspace /path/to/workspace --config dante-qwen.yaml --workflow deploy
```

For dry-run validation, set `global.exec_mode: dry-run` and `tofu.iac_directory` to the absolute DANTE `iac` directory. Keep the Visualizer enabled. For a Docker-hosted controller, publish its configured Visualizer port, for example `-p 127.0.0.1:8888:8888`.

## Call Qwen through NVCF

On the MicroK8s host, forward an unused local port:

```bash
microk8s kubectl -n dante-nvcf-stack port-forward --address=127.0.0.1 svc/llm-api-gateway 28443:8080
```

In another terminal on that host:

```bash
curl --fail-with-body --no-buffer \
  --cacert /var/tmp/dante-nvcf-sample/ca.crt \
  https://127.0.0.1:28443/v1/chat/completions \
  -H "Authorization: Bearer $(python3 -c 'import json; print(json.load(open("/var/tmp/dante-nvcf-sample/credentials.json"))["api_key"])')" \
  -H 'Content-Type: application/json' \
  -d '{"model":"qwen3.8-27b","messages":[{"role":"user","content":"Say hello."}],"max_tokens":64,"stream":true,"chat_template_kwargs":{"enable_thinking":false}}'
```
