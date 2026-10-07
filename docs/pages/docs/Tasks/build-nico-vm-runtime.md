<!-- SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved. -->
<!-- SPDX-License-Identifier: Apache-2.0 -->
# build-nico-vm-runtime

Build simulation runtime helpers and installer media from an existing
`build-nico-vm-images` workspace. Run this task on the VM build host before
`prepare-nico-dpf` or `deploy-nico-vms`. It reuses the exported DPU and host disks,
compiles the proxy and installer helpers, packages PXE media, stages the unchanged
vendor CNI image, and publishes the hardware chart and media to the workspace's
local staging registry. It does not rebuild VM disks or deploy Kubernetes resources.

The PXE builder container must already be published. A missing builder fails
without a container build fallback. Registry cache inputs are read-only; this task
does not publish to NVCR. Runtime artifacts remain local until an explicit publish
operation is requested.

| Parameter | Default | Description |
| --- | --- | --- |
| `working_directory` | required | Existing, inactive, owned `build-nico-vm-images` workspace on the runner. |
| `image_registry` | global registry | Published PXE builder source; `nico-dpf-pxe-builder` selects its override. Includes shared registry fields `repository`, `tag`, `images`, `artifact_tag`, and `artifact_publish`; publication is disabled for this task. |

```yaml
global:
  block_on_exit: always
  visualizer: {enabled: true, host: 127.0.0.1, port: 8888}
  image_registry:
    repository: nvcr.io/0494871591892252/devtech-core
tasks:
  build-nico-vm-runtime:
    working_directory: /var/tmp/dante-native-vm-images
workflows:
  build-vm-runtime: [build-nico-vm-runtime]
```

Save this as `/var/tmp/dante-runtime-workspace/dante.yaml`, then run:

```bash
dante execute --workspace /var/tmp/dante-runtime-workspace --config dante.yaml --workflow build-vm-runtime
```

The build host needs the helper compilers, Docker, Skopeo, Helm, Python/PyYAML,
and the source checkout and Scout binary recorded by the image build. No cluster
is required. The task refuses an activated or destroyed workspace and takes the
same lifecycle lock as deployment.

Results include `working_directory`, `deployment_stack_path`, `receipt_path`, and
`complete`. The receipt records SHA-256 hashes of required runtime artifacts.
Preparation checks it before configuring the host. A missing or changed artifact
fails without rebuilding. Dry-run validates configuration and records the action
without creating directories or running tools.

The DSX image publication action includes this task in `images-publish-all`.
See the [full build bundle](https://github.com/NVIDIA/dante/blob/dev/ci/dsx-publication/README.md#full-dpf-and-vm-build-bundle)
for runner prerequisites, task order, and publication scope.
