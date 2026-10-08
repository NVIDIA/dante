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
each successfully published reference and overall completion. Each push is followed
by inspection of its immutable digest; a missing digest or inconsistent disk
identity fails the task. Dry-run validates configuration and records the
publication plan without executing commands.

| Result | Description |
| --- | --- |
| `references` | Successfully published tagged OCI references. |
| `images` | Verified descriptors for each published image. |
| `images[].image`, `images[].reference` | Local image identity and its tagged registry destination. |
| `images[].digest`, `images[].vm_hash` | Immutable OCI manifest digest and VM content hash. |
| `images[].architecture` | Normalized guest architecture (`arm64` or `amd64`). |
| `images[].build_input` | Original build-input metadata when present; required by consolidated bundle publication. Build argument values are represented by hashes. |
| `complete` | True only after every configured disk is published and inspected successfully. |
