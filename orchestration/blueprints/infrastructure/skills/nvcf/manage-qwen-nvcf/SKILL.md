---
name: manage-qwen-nvcf
description: Build, deploy, verify, or remove Qwen behind the local NVCF inference gateway using DANTE tasks on an existing single-node MicroK8s host. Use for the combined demo lifecycle or Qwen-only changes to that demo.
---

<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Manage Qwen with NVCF

Use DANTE's registered tasks for lifecycle mutations. The combined
[workflow example](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/infrastructure/skills/nvcf/manage-qwen-nvcf/assets/dante-qwen-nvcf.yaml) and
[gateway verifier](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/infrastructure/skills/nvcf/manage-qwen-nvcf/scripts/verify_gateway.py) travel with this skill when exported.
The workflow uses source-built NVCF images imported into the host's MicroK8s
containerd and a pinned vLLM runtime/model snapshot.

## Select the requested scope

| Workflow | Behavior |
| --- | --- |
| `build` | Build/import NVCF images, then prepare Qwen runtime and weights. |
| `deploy` | Deploy the prepared NVCF stack, then start/register Qwen. |
| `up` | Build and deploy both components. |
| `build-qwen` | Prepare Qwen only. |
| `deploy-qwen` | Start/register prepared Qwen against an existing gateway. |
| `up-qwen` | Prepare and deploy Qwen against an existing gateway. |
| `destroy-qwen` | Remove Qwen's registration and serving container. |
| `destroy` | Remove Qwen first, then the NVCF sample stack. |

A request to connect Qwen to an already deployed gateway normally uses
`up-qwen` or `deploy-qwen`, not the full stack workflow. Building alone does
not allocate a GPU or start inference. Verification alone does not deploy
or destroy anything.

## Prepare the workspace

Reuse established host, GPU, cache, and namespace choices from the session.
Inspect missing values before asking for information. Set `SKILL_DIR` to this
skill's directory and `WORKSPACE` to the chosen DANTE workspace:

```bash
mkdir -p "$WORKSPACE"
cp "$SKILL_DIR/assets/dante-qwen-nvcf.yaml" "$WORKSPACE/dante-qwen-nvcf.yaml"
```

Preserve an existing configured workspace instead of overwriting it. Fill
the SSH placeholders and set these values:

- `deploy-qwen.backend_address`: a private IPv4 address assigned to the SSH
  host and reachable from MicroK8s pods. vLLM binds its unauthenticated
  backend here; gateway clients use authenticated HTTPS.
- `deploy-qwen.gpu_uuid` and `gpu_device`: the selected GPU UUID and matching
  `/dev/nvidiaN`. Inspect with
  `nvidia-smi --query-gpu=index,uuid,name,memory.total --format=csv,noheader`
  on the host. Do not assume GPU zero is the intended device.
- `build-qwen.cache_dir`, optionally: an existing Hugging Face cache root
  containing `hub/models--...`; otherwise the task uses its own state directory.
- Preserve matching `state_dir` and `instance` values across each component's
  three tasks. `deploy-qwen.namespace` and `destroy-qwen.namespace` must equal
  the NVCF instance plus `-models` for this example.

Keep the pinned source/model revisions and runtime digest unless the user
wants to change versions. Keep `global.block_on_exit: always` and the Visualizer
enabled in YAML. Publish the configured Visualizer port if the controller
runs in Docker, for example `-p 127.0.0.1:8888:8888`.

## Check the relevant prerequisites

On the controller, use a DANTE version containing all six tasks. NVCF builds
need authenticated `gh` access to `NVIDIA/nvcf`, unless a prepared remote
`build-nvcf-sample.source_path` is configured. GitHub credentials remain on
the controller.

On the host, check MicroK8s is ready and single-node, Docker works for the SSH
user, and Python 3.12+ and Helm 3 (standalone or MicroK8s `helm3`) are available.
NVCF build installs missing native dependencies via apt/passwordless sudo and
downloads pinned Bazel automatically. Qwen uses vLLM inside Docker; no host
pip installation is needed. It requires the NVIDIA container runtime and
enough GPU memory. The bundled 1,000,000-token FP8 configuration was tested
on an ARM64 host with a 96 GB RTX PRO 6000 Blackwell.

Check free disk space before fresh downloads/builds: model weights are
approximately 29 GB, with additional space required for runtime images,
Bazel caches, image archives, and containerd copies.

For Qwen-only deploy, confirm the model namespace and the Pylon Operator
watching it already exist. If an unmanaged model container occupies the GPU
or backend port, identify it and arrange its replacement within the user's
requested scope. These tasks deliberately do not adopt or remove unowned
containers. A name collision is not a reason to weaken ownership checks.

## Run and monitor

```bash
dante execute --workspace "$WORKSPACE" --config dante-qwen-nvcf.yaml --workflow up
```

Choose the workflow from the scope table. Monitor task results, not merely
the process exit status: DANTE remains alive serving its Visualizer after
completion because `block_on_exit` is `always`. Use a durable runner for long
builds/startup when available. Stop only the controller runner you started
after collecting its report; deployed containers and Kubernetes resources
remain until their destroy tasks run.

For a configuration-only check, use a separate validation copy with
`global.exec_mode: dry-run`, an absolute `tofu.iac_directory` pointing to the
DANTE checkout's `iac` directory, and concrete validation values replacing
placeholders. Retain the Visualizer settings. Dry-run does not prove GPU
startup, registry access, networking, or inference.

After a failure, inspect the task log and affected resource. Correct the
specific problem and retry that stage. Do not repeatedly retry unchanged
authentication, ownership, GPU, or cluster-identity failures; report the
blocking condition if it needs user input.

## Verify Qwen through the gateway

Check the Qwen InferenceEndpoint has `Ready`, `TransportReady`, and
`Registered` true. The default model ID is `qwen3.8-27b`; `test-model` is
the separate fixed-response sample and is not evidence that Qwen works.

Run the bundled verifier on the MicroK8s host, for example with SSH:

```bash
ssh "$TARGET" python3 - --model qwen3.8-27b < "$SKILL_DIR/scripts/verify_gateway.py"
```

Use SSH options appropriate to the configured host/key. The helper validates
TLS, discovery, registration, non-streaming inference, and streaming
completion. It reads the generated API key only on the host and cleans up
its temporary port-forward process group. Override `--state-dir`,
`--namespace`, or `--port` for customized NVCF settings. It requires an unused
local port and does not disable certificate verification.

Report the tested model, readiness, context setting, and inference outcome.
Short inference checks do not establish full-window retrieval quality.

## Teardown

When teardown is requested, set only the relevant task's `confirm: true` in
the selected workspace and execute `destroy-qwen` or `destroy`. The combined
destroy requires both confirmation fields and removes Qwen before NVCF.

`destroy-qwen` keeps the gateway, other models, and model/compilation caches.
`destroy-nvcf-sample` keeps MicroK8s, its unrelated workloads, the shared CRD,
and build caches. Do not add model-cache deletion, cluster teardown, or OCI
publication to a lifecycle request unless requested separately.
