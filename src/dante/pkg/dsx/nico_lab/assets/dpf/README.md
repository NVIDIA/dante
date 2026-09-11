<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# NICo DPF lab build reference

These assets and `../../dpf_build.go` are based on the vmctl
`examples/nico-local-dpf` workflow and the library scripts it consumes:

| Reference path in vmctl | DANTE use |
| --- | --- |
| `library/nico/images/build-arm64-nico.sh` | Cross-compile FMDS, agent, DHCP, and Scout; strip binaries; verify embedded versions |
| `library/nico/images/build-dpu-agent.sh` | Publish the ARM64 `dpu-agent` target |
| `library/nico/images/build-dhcp-server.sh` | Publish the ARM64 `dhcp-server` target |
| `library/nico/images/build-dpf-services.sh` | Publish FMDS and telemetry images; package copied charts and push to OCI |
| `library/nico/images/arm64-services.Dockerfile` | Runtime layout, libudev inputs, entrypoints, and FMDS packages |
| `examples/nico-local-dpf/src/flint/main.go` | Firmware-query adapter source in `flint.go.txt` |

DANTE adaptations:

- The package client renders the commands with task configuration and routes
  execution through its existing SSH, timeout, and dry-run boundary.
- Cross-compiler builds use the dedicated Buildx builder. ARM64 libudev files
  are exported from that image into the temporary service build context,
  because a docker-container Buildx builder cannot consume a daemon-local
  image through an ordinary Dockerfile `FROM` reference.
- A native Go container stage cross-compiles the reference flint adapter;
  the build host does not need its own Go installation.
- Cargo runs on every invocation to account for source changes, using its
  incremental cache. Outputs retain the reference `target-arm64-local` layout;
  the Cargo cache is isolated under `target/dante-dpf/cargo`.
- Registry/tag, binary version, chart version, and HTTP/TLS transport come
  from the build task. The complete pipeline uses DANTE's timeout and cleanup.

The VM OS/BFB and DPF operator provisioning chains are outside this service
build. These assets do not make an end-to-end DPF deployment claim.
