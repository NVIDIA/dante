<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# deploy-nvcf-sample

Deploy the local NVCF gateway → Stargate router → Pylon → model path on an existing single-node MicroK8s instance. Run `build-nvcf-sample` first with the same `state_dir` and `instance`.

The task installs the upstream `llm-gateway-stack` and `pylon-operator` charts in dedicated namespaces, generates reusable sample credentials, configures the shared CA, and waits for the endpoint's `Ready`, `TransportReady`, and `Registered` conditions. Gateway HTTPS and QUIC certificate verification remain enabled. It does not create or reset MicroK8s. Only one installation of the upstream Pylon Operator should be managed in a cluster; Helm rejects conflicting cluster-scoped resource ownership.

By default it uses the quickstart's fixed-response backend, serving `test-model`. Set `backend_address`, `backend_port`, and `model_name` to register an existing OpenAI-compatible server through a selectorless Service and EndpointSlice. The external backend must support `/health`, `/v1/models`, and `/v1/chat/completions` without a backend API key. `model_name` must exactly match `/v1/models`. Pylon receives a concurrency hint of 1.

The Qwen vLLM server on station currently binds only to host localhost. Before registering it, expose it on a cluster-reachable interface or provide a private proxy to it. A host-loopback address cannot be used as an EndpointSlice address. These tasks do not restart, expose, or destroy the external model server.

## Parameters

| Parameter | Default | Description |
| --- | --- | --- |
| `skip` | `false` | Skip this task. |
| `state_dir` | `/var/tmp/dante-nvcf-sample` | Absolute, canonical lifecycle directory **on the SSH host**. Use the same value across all three tasks. Credentials are stored here with owner-only permissions. |
| `instance` | `dante-nvcf` | Ownership identity and prefix for the dedicated `-stack`, `-operator`, and `-models` namespaces; a DNS label up to 40 characters. |
| `timeout_seconds` | `600` | Overall deployment deadline. |
| `backend_address` | empty | External backend IPv4/IPv6 address reachable from pods; empty deploys the fixed-response sample. Loopback, unspecified, multicast, and link-local addresses are rejected. |
| `backend_port` | `8000` | External backend TCP port. The cluster Service exposes port 8000. |
| `model_name` | empty | Required for external backends; empty selects `test-model` for the sample. |
| `gpu_product` | empty | Optional GPU product to report through Pylon. |

## Results and access

`executed`, `operation`, `instance`, `state_dir`, `model_name`, and `gateway_service`. Readiness confirms registration, not a complete chat-quality or 1M-token benchmark. The gateway remains a ClusterIP Service.

On the MicroK8s host, forward the gateway and use the generated CA:

```bash
microk8s kubectl -n dante-nvcf-stack port-forward svc/llm-api-gateway 28443:8080
```

In another terminal on the same host:

```bash
curl --cacert /var/tmp/dante-nvcf-sample/ca.crt https://127.0.0.1:28443/v1/models
```

Chat completions require the API key in the owner-only `credentials.json` file in `state_dir`. Keep that file private. DANTE never includes its values in task results. The upstream quickstart documents authenticated streaming requests. Preserve the gateway's unlimited overall upstream timeout for 1M-context tests; expect long prefill latency.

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
dante execute --workspace /path/to/workspace --config dante-nvcf-sample.yaml --workflow deploy
```

For dry-run validation, set `global.exec_mode: dry-run` and `tofu.iac_directory` to the absolute DANTE `iac` directory in a validation copy; keep `block_on_exit: always` and the Visualizer enabled. No SSH command, build, or cluster mutation executes in dry-run. Docker workflows must publish the configured Visualizer port, for example `-p 127.0.0.1:8888:8888`.
