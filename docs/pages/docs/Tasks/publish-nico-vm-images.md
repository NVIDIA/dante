<!-- SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved. -->
<!-- SPDX-License-Identifier: Apache-2.0 -->
# publish-nico-vm-images

Publish existing VM disks as OCI artifacts using DANTE's vm client. This task
runs independently of image builds. It never builds containers or replaces a
published tag with different content. Configure a local registry for testing;
use the NVCR namespace only when publication there is intended.

| Parameter | Default | Description |
| --- | --- | --- |
| `state_directory` | required | Absolute VM state directory containing the built images. |
| `vm_binary_path` | required | Absolute path to DANTE's vm executable. |
| `runtime_directory` | unset | Optional inactive `build-nico-vm-runtime` output. Enables publication of the complete runtime and checks that `images` covers every stack disk plus both installed OS disks. |
| `runtime_destination` | unset | Tagged OCI reference for the deterministic runtime archive; required together with `runtime_directory`. |
| `images` | required | Nonempty list of local images and OCI destinations. |
| `images[].image` | required | Local VM image name or hash. |
| `images[].destination` | required | Explicit registry/repository reference with a tag. |

```yaml
global:
  block_on_exit: always
  visualizer: {enabled: true, host: 127.0.0.1, port: 8888}
tasks:
  publish-nico-vm-images:
    state_directory: /var/tmp/dante-native-vm-images/state
    vm_binary_path: /home/ubuntu/dante/src/nico-vm-tools/linux-arm64/vm
    images:
      - image: nico-local-dpf/dpu-os
        destination: 127.0.0.1:5000/nico/dpu-os:v1
      - image: nico-local-dpf/host-os
        destination: 127.0.0.1:5000/nico/host-os:v1
workflows:
  publish-vm-images: [publish-nico-vm-images]
```

Save the workspace configuration as `/var/tmp/dante-image-workspace/dante.yaml`
and run:

```bash
dante execute --workspace /var/tmp/dante-image-workspace --config dante.yaml --workflow publish-vm-images
```

The registry must already be running. Loopback registries use HTTP; other
registries use the vm client's normal authenticated transport. Results record
each successfully published reference and overall completion. Dry-run validates
configuration and records the publication plan without executing commands.

## Complete runtime publication

The build-bundle example in `docs/examples/dsx/images/bundle.yaml` runs
`build-dpf`, `build-nico-vm-images`, `build-nico-vm-runtime`, and this task in
that order. It includes the blank host, DPU target, host OS, DPU OS, fabric/ToR,
and BMC disks. Copy that example to a build workspace, select an unused tag for
all destinations, and run:

```bash
dante execute --workspace /var/tmp/dante-image-workspace --config bundle.yaml --workflow build-bundle
```

When both runtime parameters are set, this task validates the artifact receipt,
stack image coverage, device readiness, firmware, and installation media before
pushing disks. It requires Python with PyYAML, ORAS, and Skopeo. The generated
PXE and CNI containers must be available in the build workspace's loopback
registry on port 5000. Registry credentials use the existing tool configuration.

Publication includes the six stack device packages, generated static and final
PXE containers, stock CNI container, and a deterministic `runtime.tar.gz` OCI
artifact. Its `runtime.json` records the embedded snapshot digest, NICo source
revision, disk references, device/container digests, firmware mappings, and
checksums/modes for the packaged files. The payload includes runtime helpers,
boot media, CNI archive, and DPU/host installation metadata. It excludes host
configuration, environment files, credentials, Kubernetes backups, runtime
state, and generated source trees. Deployment must render configuration from
its matching embedded source and consume these published inputs.

The `artifacts` result records every published component and verified OCI digest.
A missing input, authentication error, or conflicting existing destination fails
the task. No runtime build or deployment is performed by publication itself.

Runtime publication also includes the generated `nico-local-dpu-hardware` OCI
chart, copied by digest as `nico-dpf-hardware-chart:<tag>`. Its immutable reference
is recorded in the runtime descriptor alongside the device and container inputs.
