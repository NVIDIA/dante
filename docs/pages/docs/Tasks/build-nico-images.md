<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Build NICo Images Task

## Overview

`build-nico-images` runs upstream image targets, consumes the canonical `nico` Core image name, and
builds `crates/machine-a-tron/Dockerfile` for the simulator
image that is not part of either upstream Makefile target. Command output
streams into the DANTE report and live Visualizer.

Before starting the full image build, DANTE configures the dedicated BuildKit
builder with the target host's non-loopback DNS resolvers. On Ubuntu hosts that
use `systemd-resolved`, it reads the upstream resolvers from
`/run/systemd/resolve/resolv.conf` rather than passing the local stub resolver
into BuildKit. DANTE then retries a small BuildKit lookup of
`deb.debian.org` five times. If that preflight fails, check the target host's
DNS configuration; the task stops before running the long NICo build.

## Parameters

| Parameter | Type | Default | Required | Description |
|---|---|---|---|---|
| `skip` | boolean | `false` | No | Skip this task |
| `source_path` | string | — | Yes | Unified `infra-controller` checkout |
| `registry` | string | — | Yes | Destination registry namespace |
| `tag` | string | — | Yes | Immutable image tag |
| `target` | string | `images` | No | `images`: native service images; `images-all`: upstream multi-architecture build; `images-arm64`: ARM-only services and ARM boot artifacts on an ARM build host |
| `builder_name` | string | `dante-nico` | No | Dedicated Docker Buildx builder. Its cache is owned by this NICo deployment and can be removed safely during destroy |
| `registry_insecure` | boolean | `true` | No | Configure the dedicated builder to reach the local registry over insecure HTTP |
| `include_machine_a_tron` | boolean | `true` | No | Build and publish `<registry>/machine-a-tron:<tag>` for the detected target architecture after the upstream target |
| `timeout_seconds` | integer | `28800` | No | Complete build timeout |

## Example

```yaml
global:
  block_on_exit: always
  visualizer:
    enabled: true
    host: 0.0.0.0
    port: 8888

tasks:
  build-nico-images:
    source_path: /opt/nico/infra-controller
    registry: nico-host-1:5000/nico
    tag: dev-20260724
    target: images-arm64
    builder_name: dante-nico
    registry_insecure: true

workflows:
  build-nico:
    - build-nico-images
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
only the remote host's native architecture.

Use `images-arm64` for the native ARM Scout workflow. It runs upstream
`make images images-bfb NICO_ARCHES=arm64 DPU_ARCHES=arm64` and publishes
the ARM64 service images plus `boot-artifacts-aarch64` with an ARM64 container
platform. It does not build x86 boot artifacts or the machine-validation runner
(which upstream requires AMD64 to build). The remote build host must be ARM64.
The selected infra-controller revision must support the `NICO_ARCHES` and
`DPU_ARCHES` selectors; older checkouts are rejected before building.
Dry-run records the intended ARM64 architecture without contacting the host.

Use `images-all` only when the upstream multi-architecture hardware-artifact
scope is required; it is not an ARM-only target.

By default, DANTE reuses the same Buildx builder, registry configuration, tag,
and overall timeout budget to publish `<registry>/machine-a-tron:<tag>`. This
image targets the detected build-host architecture (`linux/arm64` for
`images-arm64`). The selected NICo checkout must contain
`crates/machine-a-tron/Dockerfile`. Set `include_machine_a_tron: false` only
when intentionally building the upstream images without the simulator.

The result records the normalized source path, registry, tag, target, detected
architecture, and expected published images, including `machine-a-tron` unless
explicitly disabled. Downstream NICo deployment tasks (`deploy-nico-core`,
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
    registry: nvcr.io/example/nico
    tag: 0838a985c3c4bcd2c38471ff85812f36882968ce
    registry_insecure: false
```
