<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Build DSX application images during deployment

## Synopsis

The Launch Layer, Exchange and VMaaS application deploy tasks accept
`build_images: true`. The default is `false`, preserving published-image
installation. Builds run on the machine running DANTE. Each image is saved to a
local archive, streamed over the task's SSH connection into `docker load` on the
target, and pushed from that target to the selected registry. Helm runs only
after every selected image has been published successfully.

## Supported tasks

| Task | Images built |
|---|---|
| `deploy-launch-layer-csc` | settings, tenant-mgmt, vpc, sg, compute-api, events, events-monitor |
| `deploy-launch-layer-dh` | inventory, baremetal-instance-controller, shard-allocation, compute-provisioning, vpc-shard, virtual-instance-controller, vm-image-controller, vm-images, sg-shard |
| `enable-vmaas-dh-services` | The same DH image set; this upgrades the same inventory release |
| `deploy-event-bus` | auth-callout, used by both CSC and DH event-bus releases |

LL and VMaaS support both upstream build layouts. Older revisions use
`services/<service>/Dockerfile` with the repository root as build context.
Newer revisions (including `v1.1.0-rc.11`) use Buck2
`//services/<service>:image` targets. DANTE selects the `localhost` profile,
builds all selected targets for the requested platform, loads their image
archives into Docker and retags them before transfer and publication. Buck2
must be installed on the runner at the version pinned by the source's
`scripts/buck2/install-buck2.sh`; its toolchain and base-image downloads must
also be accessible.
Exchange uses `auth-callout/build/package/Dockerfile` with `auth-callout` as its
build context. The selected source revision must contain all of the task's
Dockerfiles or Buck2 image targets. DH includes the VM services because an existing DH release can
already have them enabled. Building them does not enable them prematurely.

The networking, virtualization and database dependencies continue using their
published images. This option does not build KubeVirt, Kamaji, NATS, or VM guest
disk images.

## Parameters

These parameters are available on all four tasks, in addition to their existing
chart, release and deployment options.

| Parameter | Type | Default | Description |
|---|---|---|---|
| `build_images` | boolean | `false` | Enable clone, build, transfer, push and image overrides. |
| `gitlab_repo` | string | unset | Required when building. GitLab HTTPS, SSH, or `git@host:group/repo.git` URL. Embedded credentials are rejected; use the runner's configured Git authentication. |
| `image_build.git_ref` | string | unset | Required when building. Branch, tag, or full commit ID fetched from the repository. |
| `image_build.registry` | string | `nvcr.io/0494871591892252/devtech-core` | Destination registry and namespace, without scheme, tag or digest. |
| `image_build.platform` | string | `linux/arm64` | `linux/arm64` or `linux/amd64`; must match workload nodes. |
| `image_build.pull_secret` | string | unset | Existing Kubernetes pull-secret name in each affected namespace. Empty retains chart-configured secrets. |

## Requirements

The runner needs Git, Docker, access to the source repository and build base
images, and disk space for the checkout and one saved image at a time. For a
non-native platform its Docker builder must already support that platform.
The target SSH user needs access to a Docker daemon and existing Docker registry
push authentication. Kubernetes nodes must reach the destination registry;
pull secrets must permit access to that namespace. Docker loading on the target
does not import images into MicroK8s/containerd: Kubernetes pulls the published
images from the registry.

The source checkout does not replace the Helm chart. Select a compatible chart
using `launch_layer_version`, `chart`, or Exchange's `releases` overrides.
The generated image values are applied last, after user-supplied values files.
Images use a tag containing the resolved source commit, architecture and unique
build suffix so repeated builds do not reuse cached tags. LL repositories are
named `mono-<service>`; Exchange uses `auth-callout`.

## Example

Merge these task settings into an existing DSX workspace. Replace the Exchange
mirror URL with your GitLab repository. The registry pull secret must already
exist in `launchlayer-csc`, `launchlayer-dh`, `event-bus-csc` and `event-bus-dh`.
Run the existing workflows in their prerequisite order.

```yaml
global:
  block_on_exit: always
  visualizer:
    enabled: true
    host: 0.0.0.0
    port: 8888
  defaults:
    launch_layer_version: v1.1.0-rc.11

tasks:
  deploy-launch-layer-dh:
    build_images: true
    gitlab_repo: ssh://git@gitlab-master.nvidia.com:12051/ncp/vmaas/services.git
    image_build:
      git_ref: v1.1.0-rc.11
      platform: linux/arm64
      pull_secret: devtech-core-registry
  deploy-launch-layer-csc:
    build_images: true
    gitlab_repo: ssh://git@gitlab-master.nvidia.com:12051/ncp/vmaas/services.git
    image_build:
      git_ref: v1.1.0-rc.11
      pull_secret: devtech-core-registry
  enable-vmaas-dh-services:
    build_images: true
    gitlab_repo: ssh://git@gitlab-master.nvidia.com:12051/ncp/vmaas/services.git
    image_build:
      git_ref: v1.1.0-rc.11
      pull_secret: devtech-core-registry
  deploy-event-bus:
    build_images: true
    gitlab_repo: git@gitlab.example.com:team/dsx-exchange.git
    image_build:
      git_ref: v2.9.0
      registry: nvcr.io/0494871591892252/devtech-core
      pull_secret: devtech-core-registry
```

## Repeated runs, failures and dry-run

Each enabled task performs a fresh checkout and build; Docker's build cache can
reuse layers. The VMaaS task inherits DH chart values from the DH result in the
same workflow run when it inherits that chart. It can then reuse those images
with `build_images: false`, or build a new set with `true`. A separate invocation
with builds disabled returns to the configured published-image path unless
explicit chart values preserve the desired custom image references.

The temporary local checkout and archive are removed on success or failure.
Built/loaded Docker images and successfully pushed tags are retained. A later
failure does not remove earlier pushes; it prevents Helm deployment. The small,
unique `/tmp/dante-source-images-*.yaml` values file stays on the target for
Helm retries and inspection. No registry retention or pruning policy is changed.

With `global.exec_mode: dry-run`, the package validates options and records the
intended build/transfer/push action without cloning, building, reading archives,
transferring, pushing or writing the generated values file. For a local workflow
dry-run, also set `tofu.iac_directory` to the repository's absolute `iac` path in
a validation copy of the workspace YAML.
