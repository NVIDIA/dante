<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Build NICo Images Task

## Overview

`build-nico-images` runs the supported upstream `make images` or
`make images-all` target and publishes the temporary `nvmetal-carbide` Core
alias when requested. Command output streams into the DANTE report and live
Visualizer.

## Parameters

| Parameter | Type | Default | Required | Description |
|---|---|---|---|---|
| `skip` | boolean | `false` | No | Skip this task |
| `source_path` | string | — | Yes | Unified `infra-controller` checkout |
| `registry` | string | — | Yes | Destination registry namespace |
| `tag` | string | — | Yes | Immutable image tag |
| `target` | string | `images` | No | `images` or `images-all` |
| `builder_name` | string | `dante-nico` | No | Dedicated Docker Buildx builder. Its cache is owned by this NICo deployment and can be removed safely during destroy |
| `registry_insecure` | boolean | `true` | No | Configure the dedicated builder to reach the local registry over insecure HTTP |
| `create_core_alias` | boolean | `true` | No | Ask the unified build to publish `nvmetal-carbide` alongside `nico` for installer compatibility |
| `timeout_seconds` | integer | `28800` | No | Complete build timeout |

## Example

```yaml
tasks:
  build-nico-images:
    source_path: /opt/nico/infra-controller
    registry: spark-devtech1:5000/nico
    tag: dev-20260724
    target: images
    builder_name: dante-nico
    registry_insecure: true
```

## Output

Before building, DANTE runs `uname -m` on the SSH target. It normalizes
`x86_64` to `amd64` and `aarch64` to `arm64`, then asks the upstream build to
produce only that architecture for the service-only `images` target.
Unsupported target architectures fail before the container build starts. The
complete `images-all` hardware-artifact target retains its upstream
multi-architecture scope because those artifacts may execute on machines that
differ from the SSH build target.

The `images` target does not expose an architecture override: it always builds
only the remote host's native architecture. Use `images-all` when the upstream
multi-architecture hardware-artifact scope is required.

The result records the registry, tag, target, detected architecture, and
expected published images. Downstream NICo deployment tasks (`deploy-nico-core`,
`deploy-nico-rest`, `deploy-nico-flow`, and `deploy-nico-site-agent`) consume
this result and use its registry/tag as defaults for `global.image.repository`
and `global.image.tag`. Build-derived settings are the lowest-precedence Helm
values; an explicit `values_path` setting wins over them, and an inline
`values` setting wins over both.

For a remote registry, set it here once rather than repeating it on every
downstream task:

```yaml
tasks:
  build-nico-images:
    registry: nvcr.io/0494871591892252/devtech-core
    tag: 0838a985c3c4bcd2c38471ff85812f36882968ce
    registry_insecure: false
```
