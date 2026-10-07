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
