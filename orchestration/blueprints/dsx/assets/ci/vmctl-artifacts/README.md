<!-- SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved. -->
<!-- SPDX-License-Identifier: Apache-2.0 -->

# Build ARM64 vmctl artifacts

Run from a Linux ARM64 host with Go 1.26.10, Python 3.9+, GCC/G++, glibc development headers, and ordinary build utilities installed. The ARM64 CGO helper uses `aarch64-linux-gnu-gcc`, matching DANTE's adapter; set `DPU_CC` to select another ARM64 compiler. The script selects Go 1.26.10 explicitly; Go may download that toolchain if it is not already present.

```bash
bash ci/vmctl-artifacts/build-arm64.sh --work-dir /var/tmp/dante-artifacts
```

The default build uses local state. To publish them using the registry credentials already available through `DOCKER_CONFIG`, install ORAS and add `--publish`:

```bash
bash ci/vmctl-artifacts/build-arm64.sh \
  --work-dir /var/tmp/dante-artifacts \
  --registry nvcr.io/0494871591892252/devtech-core \
  --publish
```

The work directory holds private daemon state and a local helper cache. Publication uses `vm devices push` for native packages and ORAS for helper layers. Existing tags must match the verified local content. A fresh work directory rebuilds helpers locally.

The script verifies all files in the embedded DPF snapshot manifest, stages private copies, and applies the same Go import adaptation as DANTE. It builds the native `mlx5` and `power_reset_controller` device packages, the DPF Go utilities, the hardware/flint shims, the BMC virsh shim, the TFTP helper, and the ARM64 CGO `mlx5-backend`. It reuses DANTE's `helper-cache.sh`, so helper cache keys and publication behavior match deployment builds. The CGO helper key includes the verified and adapted source/SDK closure, Go toolchain, C compiler, and target libc. `--amd64-tools` also cross-compiles the pure-Go guest helpers; native device packages and `mlx5-backend` remain ARM64.

The OCI append helper is included. Proxy sources receive the same stable adaptations as deployment; BMC media paths are selected at service startup. Each helper key covers its selected Go dependencies, module files, embedded assets, and toolchain, so unrelated helpers or a differently compiled vmctl executable do not invalidate it.

Outputs are under `bin/`, native package metadata under `reports/devices.json`, and the verified source inventory under `reports/source-preparation.json`. `reports/build.json` lists package digests, build-input identities, executable hashes, and checked CPU architectures.

This is a build-only entry point. Run native-QEMU host setup separately with its required dependencies and privileges. VM image builds through Packer, host service configuration, and VM deployment are outside this script.
