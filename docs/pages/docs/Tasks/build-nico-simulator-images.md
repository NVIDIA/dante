<!-- SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved. -->
<!-- SPDX-License-Identifier: Apache-2.0 -->

# build-nico-simulator-images

Clones pinned Stratum and RMS sources on the configured SSH build host, builds native images, and pushes them to the configured registry. Stratum uses its upstream Bazel release OCI target; RMS uses its upstream Docker release target with a generated build-only overlay that limits Cargo jobs and disables HTTP/2 multiplexing. Source checkouts remain unchanged.

Before tagging or pushing the Stratum image, DANTE runs `/stratumsim --version` in the freshly loaded native container with networking disabled. The check has a 30-second deadline and a 5-second termination grace period. A startup error or timeout fails the build task before any simulator images are published. This catches executable or image packaging failures that a successful compile alone does not detect.

The Linux host must provide Docker, Git, `timeout`, `awk`, `mold`, and the Bazel version required by Stratum's `.bazelversion`. Git and registry access use the host's existing authorized credentials. ARM64 and AMD64 targets are selected from the host architecture; cross-compilation is not provided. Live integration has been exercised on ARM64.

| Parameter | Default | Description |
| --- | --- | --- |
| `build_cache.root` | empty | Absolute build-host Cargo cache directory. Defaults to `/var/tmp/dante-cargo-cache-UID/v1`; use the same path across build tasks. |
| `build_cache.cold` | `false` | Disable Docker layer reuse. Requires an explicit fresh cache root; see the [benchmark procedure](deploy-nico.md#measuring-build-cache-performance). |
| `build_cache.rebuild` | `false` | Invalidate local Docker RUN layers while retaining Cargo caches for warm-dependency benchmarks. |
| `build_fleet_network` | `false` | Also build and publish a Python 3.12/iproute2 runtime for the isolated factory TCP bridge; returned as `network_image`. |
| `skip` | `false` | Skip the task. |
| `source_root` | Required | Parent directory for clean `stratum` and `nv-rms` checkouts. |
| `stratum_repository` | Required | Operator-authorized Stratum Git URL. |
| `stratum_revision` | Required | Full 40-character immutable commit ID. |
| `rms_repository` | `https://github.com/NVIDIA/nv-rms.git` | RMS source repository. |
| `rms_revision` | Required | Full 40-character immutable commit ID. |
| `registry` | Required | Build-host Docker repository prefix, without URL scheme. |
| `bazel_path` | `bazel` | Bazel executable on the build host. |
| `bazel_cache_path` | `<source_root>/.dante-simulator-build/bazel-cache` | Optional explicit persistent cache path. |
| `jobs` | `4` | Compiler concurrency, 1 to 64. |
| `timeout_seconds` | `2700` | Per-build deadline, 1 to 14400 seconds. |
| `stratum_patch_path` | None | Optional build-host patch file applied only during the Stratum build. |
| `stratum_patch_sha256` | None | Required SHA256 when using a patch; included in the image tag and build result. |

Configure repository access and replace the example revision placeholders with verified commits before running:

```yaml
global:
  environment: generic-k8s
  block_on_exit: always
  visualizer:
    enabled: true
    host: 127.0.0.1
    port: 8888
tasks:
  build-nico-simulator-images:
    source_root: /srv/dante/simulator-sources
    stratum_repository: ssh://git@git.example.com/simulation/stratum.git
    stratum_revision: REPLACE_WITH_VERIFIED_40_CHARACTER_COMMIT
    rms_revision: REPLACE_WITH_VERIFIED_40_CHARACTER_COMMIT
    registry: registry.example.com/nico-lab
workflows:
  build-simulators:
    - build-nico-simulator-images
```

Set the workspace `ssh` configuration for the build host. Run `dante execute --workspace <workspace> --workflow build-simulators`. Results contain source revisions and image tags derived from the first 12 commit characters. Use a node-reachable registry address when configuring the deploy tasks; build-host `localhost` is not automatically a node-accessible endpoint.

Dry-run records the build plan without connecting, cloning, compiling, or pushing; `planned` is true. This task does not deploy NICo or register a site. Combine it with `checkout-nico-source`, `build-nico-images`, `deploy-rms`, `deploy-stratum-sim`, and the site registration/import tasks. For an isolated factory site, use the [factory workflow](https://github.com/NVIDIA/dante/tree/dev/docs/examples/dsx/nico-simulator-factory), which prepares its own Core database, site agent and Flow service.
