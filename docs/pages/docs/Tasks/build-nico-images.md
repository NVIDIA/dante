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

Set `dpf.enabled: true` to additionally build the DPF deployment's ARM64
service images (`forge-dpu-agent`, `forge-dhcp-server`, `carbide-fmds`,
`otelcol-contrib`, and `transceiver-exporter`) and publish four OCI charts:
`nico-dpu-agent`, `nico-dhcp-server`, `nico-fmds`, and `nico-otelcol`.
The service binaries are cross-compiled from the selected NICo checkout with
`cargo build --locked`; DPF does not require a Core compiler feature flag.
The DPF build compiles FMDS, the DPU agent, DHCP, and Scout,
strips all four binaries, and checks the embedded version in FMDS, the agent,
and Scout before publishing. Scout remains available in the build output for
the later VM-image workflow. The agent and DHCP runtime images include
cross-compiler-provided ARM64 libudev.
FMDS uses the selected NICo checkout's unchanged
`bluefield/containers/carbide-fmds/Dockerfile` and its distroless runtime, with
the compiled binary staged in a temporary build context.
Each DPF cross-compiler or service-image Buildx command allows three attempts
for transient registry failures, waiting 5 seconds and then 15 seconds. This
covers incomplete token responses, connection failures, timeouts, and HTTP
429/5xx responses. Explicit authentication denials and build errors fail
immediately. Each attempt streams its output into the report. Retries reuse
the existing builder cache and remain within `timeout_seconds`; earlier image
builds and Cargo compilation are not repeated.
Helm packages a temporary copy of the service charts.
The packaged DPU-agent chart adds an optional `forgeSystem.apiServer` value
to its existing agent configuration. Empty retains the chart's default endpoint;
DPF preparation selects Core's direct port 1079. Signing and
supplemental network settings remain in the same configuration file.
The DPU agent image includes the lab's `flint` firmware-query adapter
and is intended for the modeled DPU hardware, not physical BlueField devices.

This build prepares service images and charts. It does not install the DPF
operator or build the VM-compatible DPU OS/BFB, HBN/OVS-CNI adapters,
or firmware media. With DPF enabled, the build omits upstream physical BlueField
BFB artifacts. `images-arm64` builds the ARM service images and ARM machine
validation; `images-all` also retains the x86 host PXE artifacts.
For a modeled ARM64 DPF lab, use `target: images` with `dpf.enabled: true`.
This builds native services and the DPF artifacts without requiring upstream
`images-machine-validation-arm` or `images-bfb-arm` targets. The `images-arm64`
mode checks that its required targets exist before starting any image build.

Run [prepare-nico-dpf](prepare-nico-dpf.md) to build those modeled hardware
inputs for DANTE's existing MicroK8s control plane.

## Parameters

| Parameter | Type | Default | Required | Description |
|---|---|---|---|---|
| `skip` | boolean | `false` | No | Skip this task |
| `source_path` | string | — | Yes | Unified `infra-controller` checkout |
| `registry` | string | — | Yes | Destination registry namespace |
| `tag` | string | — | Yes | Immutable image tag |
| `target` | string | `images` | No | `images`: native service images; `images-all`: multi-architecture services and hardware artifacts; `images-arm64`: ARM services and machine validation on an ARM build host. With DPF disabled, the latter two also build physical BlueField BFB/ARM boot artifacts; DPF preparation supplies the modeled firmware instead. |
| `builder_name` | string | `dante-nico` | No | Dedicated Docker Buildx builder. Its cache is owned by this NICo deployment and can be removed safely during destroy |
| `registry_insecure` | boolean | `true` | No | Configure the dedicated builder to reach the local registry over insecure HTTP |
| `include_machine_a_tron` | boolean | `true` | No | Build and publish `<registry>/machine-a-tron:<tag>` for the detected target architecture after the upstream target |
| `dpf.enabled` | boolean | `true` | No | Additionally build and publish the five ARM64 DPF lab service images and four OCI charts |
| `dpf.chart_version` | string | `0.1.0` | No | Complete SemVer version for all four charts; use a new version when publishing changed charts |
| `dpf.build_version` | string | `v0.0.0-dante` | No | Version embedded in cross-compiled service binaries; must be SemVer with a `v` prefix |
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
    target: images
    builder_name: dante-nico
    registry_insecure: true
    dpf:
      enabled: true
      chart_version: 0.1.0
      build_version: v0.0.0-dante

workflows:
  build-nico:
    - build-nico-images
```

## Output

Before building, DANTE runs `uname -m` on the SSH target. It normalizes
`x86_64` to `amd64` and `aarch64` to `arm64`, then asks the upstream build to
produce only that architecture for the service-only `images` target.
Unsupported target architectures fail before the container build starts. The
`images-all` target retains multi-architecture service builds, machine
validation, and x86 host PXE artifacts. With DPF disabled it also builds
physical BlueField BFB artifacts.

The upstream `images` invocation uses the remote host's native architecture
and does not expose an architecture override. Additional DPF service images
always target ARM64.

With DPF disabled, use `images-arm64` for the native ARM Scout workflow. It runs
upstream
`make images images-machine-validation-arm images-bfb-arm NICO_ARCHES=arm64 DPU_ARCHES=arm64`
and publishes the ARM64 service images, machine-validation runner and
`boot-artifacts-aarch64` with an ARM64 container platform. It does not build x86
boot artifacts. The remote build host must be ARM64.
The selected infra-controller revision must support the `NICO_ARCHES` and
`DPU_ARCHES` selectors; older checkouts are rejected before building.
Dry-run records the intended ARM64 architecture without contacting the host.

With `dpf.enabled: true`, `images-arm64` runs `make images images-machine-validation-arm` with the ARM64
architecture selectors and then builds the five DPF service images and four
charts. It omits `images-bfb-arm` and `boot-artifacts-aarch64`;
`prepare-nico-dpf` builds the modeled DPU firmware and boot media using the
compiled Scout binary.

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

With DPF enabled, `images` also includes the five DPF service image names, and
`dpf_charts` contains their complete OCI chart references and versions.
`dpf_enabled` records whether that artifact group was built. Images use the
normal `<registry>/<image>:<tag>` convention; charts use `dpf.chart_version`
with `tag` recorded as their application version.

DPF service images always target `linux/arm64`, including on AMD64 build hosts.
The builder must support ARM64 container execution (native ARM64 or configured
emulation). DANTE does not install emulation during this task. Helm with OCI
support and binutils `strings` must be installed on the build host.
`registry_insecure` also controls
Helm's `--plain-http` transport; TLS registry builds omit it.

Required source files and chart names are checked before starting any image
build. Temporary build contexts and chart packages are removed on success or
failure. Cargo outputs remain under `<source_path>/target-arm64-local`;
DANTE's isolated Cargo cache uses
`<source_path>/target/dante-dpf/cargo`,
and the local cross-compiler image is named `<builder_name>-dpf-cross:<tag>`.
The existing Buildx builder and overall timeout cover the additional builds.
Dry-run records these operations and returns the expected artifact inventory
without compiling or publishing them.

Run `prepare-nico-lab-config` with `dpf.enabled: true` after this task to set
Core's `[dpf.services.*]` image and chart references from the build result.
Its `dpf` options can override the registry, tag, repository, and chart version
for prebuilt artifacts. The Core chart's `global.image` defaults alone do not
configure these DPF service tables.

For a remote registry, set it here once rather than repeating it on every
downstream task:

```yaml
tasks:
  build-nico-images:
    registry: nvcr.io/example/nico
    tag: 0838a985c3c4bcd2c38471ff85812f36882968ce
    registry_insecure: false
```

DPF settings must use this task’s `dpf` mapping. This replaces the flat
`dpf_*` options; update existing configurations to the nested format.
Omitting `dpf` keeps DPF enabled (its default).
