<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# NICo DPF service build assets

These assets support the ARM64 service image and chart builds in
`../../dpf_build.go`.

| Asset | Purpose |
| --- | --- |
| `services.Dockerfile` | Runtime images for the DPU agent and DHCP server, with ARM64 libudev and service entrypoints. |
| `flint.go.txt` | Firmware-query adapter for the modeled DPU hardware. |
| `configure-agent-chart.py` | Adds the optional `forgeSystem.apiServer` setting to the DPU-agent chart. |

Build behavior:

- The package client renders the commands with task configuration and routes
  execution through its existing SSH, timeout, and dry-run boundary.
- Cross-compiler builds use the dedicated Buildx builder. ARM64 libudev files
  are exported from that image into the temporary service build context,
  because a docker-container Buildx builder cannot consume a daemon-local
  image through an ordinary Dockerfile `FROM` reference.
- A native Go container stage cross-compiles the flint adapter;
  the build host does not need its own Go installation.
- Cargo runs on every invocation to account for source changes, using its
  incremental cache. Outputs use the `target-arm64-local` directory;
  the Cargo cache is isolated under `target/dante-dpf/cargo`.
- Registry/tag, binary version, chart version, and HTTP/TLS transport come
  from the build task. The complete pipeline uses DANTE's timeout and cleanup.

The build compiles FMDS, the DPU agent, DHCP, and Scout, strips the binaries,
and checks embedded versions before publication. FMDS and telemetry images use
Dockerfiles from the configured NICo checkout; service charts are packaged from
that checkout and published to OCI.

`prepare-nico-dpf` builds the VM OS/BFB and hardware inputs.
`deploy-nico-prerequisites` installs the DPF operator.
