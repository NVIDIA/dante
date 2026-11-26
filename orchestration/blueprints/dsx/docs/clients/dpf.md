<!-- SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved. -->
<!-- SPDX-License-Identifier: Apache-2.0 -->
# DPF client

`pkg/dsx/dpf` owns DPF service build recipes, chart packaging, artifact identity,
and the standalone build/deploy clients. `pkg/dsx/buildhost` provides shared
BuildKit setup and public-base-image authentication. The NICo builder delegates
to the DPF recipes through compatibility adapters; there is no DPF-only mode
flag on the NICo builder.

| API | Behavior |
| --- | --- |
| `NewLocalClient()` | Execute through DANTE's local command client. |
| `NewClient(ssh)` | Execute through DANTE's SSH client. |
| `Client.Build(types.BuildConfig)` | Validate a clean pinned checkout; build and publish five ARM64 service images and four charts. |
| `Client.Deploy(types.DeployConfig)` | Validate and install ordered packaged charts, then apply supplied manifests server-side, preserving field ownership conflicts. No builders are reachable. |
| `ServiceIdentity` | Compute the existing content-derived service identity; extraction preserves cache identities. |

Both execution paths explicitly support dry-run. The standalone tasks depend
only on their own configuration and global connection/chart defaults. DPF does
not import NICo task configurations, parent results, or VM simulation packages.

Complete configuration and examples are documented in
[`build-dpf`](../tasks/build-dpf.md) and [`deploy-dpf`](../tasks/deploy-dpf.md).

Explicit `service_credentials` generate random values only for absent secrets,
preserve existing data, and use DPF secret replication for tenant clusters.
Credential values are never included in command output.
