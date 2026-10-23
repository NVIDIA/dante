<!-- SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved. -->
<!-- SPDX-License-Identifier: Apache-2.0 -->
# build-dpf

Build and publish ARM64 DPF service images and OCI charts from a clean,
explicitly pinned infra-controller checkout. This standalone task produces the
DPU agent, DHCP server, FMDS, OpenTelemetry collector, and transceiver exporter
images, plus the four service charts. Scout is cross-compiled and returned as a
local build-host path. It does not build the upstream DPF operator, VM images,
NICo Core, or machine-a-tron, and does not access Kubernetes.

This is an explicit source build, using Cargo and BuildKit caches. It does not
use the broad `publish-dsx-images` inventory or silently substitute published
service containers. Use `pull-dsx-images` when prepared containers are wanted.
The existing NICo combined builder delegates to the same DPF recipes.

## Parameters

| Parameter | Default | Description |
| --- | --- | --- |
| `local` | `false` | Execute on the DANTE runner; otherwise use workspace SSH. |
| `source_path` | required | Absolute path to a clean source checkout on the build host. |
| `source_revision` | required | Full lowercase 40-character commit; must match checkout HEAD. |
| `registry` | `nvcr.io/0494871591892252/devtech-core` | Destination namespace for all images and charts. |
| `tag` | `v1` | Service image tag. Use a distinct tag when retaining multiple builds. |
| `chart_version` | `1.0.0` | Helm requires a complete SemVer chart version. |
| `build_version` | `v1.0.0` | Complete SemVer embedded in service binaries. |
| `builder_name` | `dante-dpf` | Dedicated Buildx builder; `default` is rejected. |
| `registry_insecure` | `false` | Configure HTTP publication for a local registry. |
| `build_cache.root` | empty | Absolute build-host Cargo cache root; defaults to `/var/tmp/dante-cargo-cache-UID/v1`. Share the path with other source-build stages. |
| `build_cache.cold` | `false` | Disable Docker layer reuse; requires an explicit fresh root. See [benchmark setup](deploy-nico.md#measuring-build-cache-performance). |
| `build_cache.rebuild` | `false` | Invalidate local Docker RUN layers while retaining Cargo caches for warm-dependency benchmarks. |
| `reuse_builder` | `false` | Use an existing builder without changing its configuration. Otherwise recreate the named builder while retaining its cache. |
| `timeout_seconds` | `28800` | Limit for the complete source build and publication. |
| `chart_registry` | global defaults | Shared chart-cache configuration; see the [NICo client](../Clients/nico.md). |

## Example

Run on a prepared ARM64 Linux builder with Docker/Buildx, Helm, Python, Git,
GNU binutils and a local registry. Existing registry credentials are used.

```yaml
global:
  block_on_exit: always
  visualizer: {enabled: true, host: 127.0.0.1, port: 8888}
tasks:
  build-dpf:
    local: true
    source_path: /home/devtech1/nico/dante-native-20261007/infra-controller
    source_revision: b2a72e643609a8c188d06fb31ee2781c638d6bf8
    registry: 127.0.0.1:5000/dante-native-v1
    registry_insecure: true
    tag: v1
workflows:
  build: [build-dpf]
```

Save as `dante.yaml` in your workspace, then run
`dante execute --workspace /absolute/path/to/workspace --config dante.yaml --workflow build`.

Results include full image and chart references, source revision, Scout binary
path, and `complete`. Dry-run validates configuration and records the operation
without executing tools or publishing artifacts; `complete` remains false.

The DSX image publication action includes this task in `images-publish-all`.
See the [full build bundle](https://github.com/NVIDIA/dante/blob/main/ci/dsx-publication/README.md#full-dpf-and-vm-build-bundle)
for runner prerequisites, task order, and publication scope.
