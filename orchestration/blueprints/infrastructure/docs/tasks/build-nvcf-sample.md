<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# build-nvcf-sample

Build the five images used by the [NVCF inference-endpoints quickstart](https://github.com/NVIDIA/nvcf/blob/feat/new-llm-stack/docs/dev/inference-endpoints-quickstart.md) on an SSH-reachable MicroK8s host: Pylon Operator, LLM API gateway, Stargate router, Pylon transport, and the fixed-response OpenAI-compatible sample.

The task runs the upstream Bazel `image_load` targets, verifies Linux/host architecture, gives each image a content-derived tag, and imports it into MicroK8s containerd. The Linux build retains linker sections for compatibility with Protobuf's upb registry under the upstream Zig toolchain. It snapshots the relevant Helm charts and resolves their dependencies. It does not push to an OCI registry, create a k3d cluster or change the selected Kubernetes context.

## Requirements

By default, DANTE resolves `NVIDIA/nvcf` at `feat/new-llm-stack` to a commit using the controller's authenticated GitHub CLI, downloads that commit's archive, and transfers it over SSH. GitHub credentials stay on the controller. The DANTE image includes `gh`; host installations need an authenticated `gh` with repository access. Alternatively, set `source_path` to use existing remote source.

The SSH host needs Python 3.12+, Docker, and an existing single-node MicroK8s cluster with Helm 3 (standalone or the `helm3` addon). DANTE automatically installs missing native build dependencies through apt and downloads the source's pinned Bazel release for the host architecture, verifying its SHA-256 before execution. The SSH user needs Docker/MicroK8s access and passwordless sudo for missing apt packages. Bazel and source snapshots live under `state_dir`; no manual source checkout or Bazel installation is needed. Public base-image pulls use an empty Docker config to avoid stale NGC credentials.

Imported images are local to the SSH host; multi-node image distribution is not supported. Leave space for source, Bazel caches, five image archives, Docker images, and containerd copies. Destroy retains build tools and caches.

## Parameters

| Parameter | Default | Description |
| --- | --- | --- |
| `skip` | `false` | Skip this task. |
| `state_dir` | `/var/tmp/dante-nvcf-sample` | Absolute, canonical lifecycle directory **on the SSH host**. Use the same value across all three tasks. Credentials are stored here with owner-only permissions. |
| `instance` | `dante-nvcf` | Ownership identity and prefix for the dedicated `-stack`, `-operator`, and `-models` namespaces; a DNS label up to 40 characters. |
| `source_path` | empty | Optional absolute path to prepared remote source; bypasses source download. |
| `source_repository` | `NVIDIA/nvcf` | GitHub owner/repository downloaded by the controller. |
| `source_revision` | `feat/new-llm-stack` | Branch, tag, or commit resolved to an immutable source snapshot. |
| `timeout_seconds` | `7200` | Timeout for controller source acquisition and, separately, remote setup/build/import/chart preparation. |

## Results

`executed`, `operation`, `instance`, and `state_dir`. `executed` is true only after successful completion. `build.json` in the remote state directory records the image references, frozen chart directory, cluster identity, and downloaded source provenance. Deploy refuses a build made for a different cluster. Rebuild to refresh the images and charts; prior build artifacts are retained.

## Example

Copy [`dante-nvcf-sample.yaml`](https://github.com/NVIDIA/dante/blob/main/orchestration/docs/examples/nvcf/dante-nvcf-sample.yaml) into your workspace, fill in `ssh`, and ensure the controller can access the NVCF repository. Stable runtime settings belong in YAML:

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
dante execute --workspace /path/to/workspace --config dante-nvcf-sample.yaml --workflow build
```

For dry-run validation, set `global.exec_mode: dry-run` and `tofu.iac_directory` to the absolute DANTE `iac` directory in a validation copy; keep `block_on_exit: always` and the Visualizer enabled. No SSH command, build, or cluster mutation executes in dry-run. Docker workflows must publish the configured Visualizer port, for example `-p 127.0.0.1:8888:8888`.
