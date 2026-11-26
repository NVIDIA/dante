<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Build DSX application images during deployment

## Synopsis

Set `global.image_registry.repository` to reuse DSX images between test runs.
Each enabled task resolves its image references, checks the registry and pulls
available images. Missing images are built from the task's configured source
and published before deployment. Authentication failures, connection errors and
platform mismatches fail the task instead of silently starting a source build.

With `ngc.api_key` and an NVCR cache, these tasks also create or update the
Dante-owned `dante-dsx-registry` Kubernetes pull secret before their Helm
deployment. It is created in the selected Launch Layer or Exchange deployment
namespaces and used for the cached application images. Existing upstream
Launch Layer credentials remain separate. An explicit `image_build.pull_secret`
selects an existing caller-managed secret instead; Dante does not overwrite it.

Use [publish-dsx-images](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/docs/tasks/publish-dsx-images.md) to populate the repository ahead
of test runs. Without `image_registry`, the existing `build_images` option keeps
its original behavior: `false` installs the configured published images;
`true` builds source images on the runner, transfers them to the target Docker
daemon and publishes them before Helm runs.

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
| `build_images` | boolean | `false` | Enable the original source-build path when no shared image repository is configured. |
| `image_registry.repository` | string | inherit global | Base repository for cached images; task values override `global.image_registry.repository`. |
| `image_registry.tag` | string | existing version or `0.0.1` | Optional common tag override for this task. |
| `image_registry.images.<key>.repository` | string | inherit task/global | Optional base repository for one image. |
| `image_registry.images.<key>.path` | string | `<key>` | Relative image path; Launch Layer keys are `mono-<service>` and Exchange uses `auth-callout`. |
| `image_registry.images.<key>.tag` | string | inherit task/global or existing version | Tag override for one image. |
| `gitlab_repo` | string | unset | Required when building. GitLab HTTPS, SSH, or `git@host:group/repo.git` URL. Embedded credentials are rejected; use the runner's configured Git authentication. |
| `image_build.git_ref` | string | unset | Required when building. Branch, tag, or full commit ID fetched from the repository. |
| `image_build.registry` | string | `nvcr.io/0494871591892252/devtech-core` | Destination registry and namespace, without scheme, tag or digest. |
| `image_build.platform` | string | `linux/arm64` | `linux/arm64` or `linux/amd64`; must match workload nodes. |
| `image_build.pull_secret` | string | automatic for NVCR cache with `ngc.api_key` | An explicit value selects an existing caller-managed Kubernetes pull secret. Empty selects Dante's owned `dante-dsx-registry` for authenticated NVCR caching; otherwise retains chart-configured secrets. |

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
With the shared repository enabled, known versions are retained: Launch Layer
uses its configured source ref and Exchange uses its configured release tag.
Images without a known version start at `0.0.1`. Increase the tag when the source
or build inputs change. The legacy source-build path retains its generated
commit/architecture/build-suffix tags.

The NVCR team namespace accepts one image name after `devtech-core`; use
`mono-settings`, `auth-callout`, and similar names. An extra `/dsx/`
level is rejected by that registry.

## Example

Merge these task settings into an existing DSX workspace. This example explicitly
selects a caller-managed registry pull secret, which must already exist in
`launchlayer-csc`, `launchlayer-dh`, `event-bus-csc` and `event-bus-dh`. To use
automatic creation from `ngc.api_key`, omit the four `pull_secret` overrides.
Run the existing workflows in their prerequisite order.

```yaml
global:
  image_registry:
    repository: nvcr.io/0494871591892252/devtech-core
  block_on_exit: always
  visualizer:
    enabled: true
    host: 0.0.0.0
    port: 8888
  defaults:
    launch_layer_version: v1.1.0-rc.11

tasks:
  deploy-launch-layer-dh:
    gitlab_repo: https://github.com/dsx-ai-factory/nvicp.git
    image_build:
      git_ref: v1.1.0-rc.11
      platform: linux/arm64
      pull_secret: devtech-core-registry
  deploy-launch-layer-csc:
    image_registry:
      images:
        mono-settings:
          # Other images inherit the global repository and default path.
          repository: nvcr.io/0494871591892252/devtech-core
          path: mono-settings
          tag: v1.1.0-rc.11
    gitlab_repo: https://github.com/dsx-ai-factory/nvicp.git
    image_build:
      git_ref: v1.1.0-rc.11
      pull_secret: devtech-core-registry
  enable-vmaas-dh-services:
    gitlab_repo: https://github.com/dsx-ai-factory/nvicp.git
    image_build:
      git_ref: v1.1.0-rc.11
      pull_secret: devtech-core-registry
  deploy-event-bus:
    gitlab_repo: https://github.com/NVIDIA/dsx-exchange.git
    image_build:
      git_ref: v2.9.0
      pull_secret: devtech-core-registry
```

## Repeated runs, failures and dry-run

A registry hit avoids a source build. Missing images require configured source
repository/revision and the relevant Docker or Buck2 toolchain. A failed build
does not overwrite the requested tag with a partial image. The VMaaS task can
reuse the DH images through the same shared repository and image versions.

Set the workflow's top-level `ngc.api_key` to authenticate automatically when
the local or remote builder uses cached NVCR images. An empty value uses
`DANTE_NGC_API_KEY`, `NGC_CLI_API_KEY`, or `NGC_PERSONAL_API_KEY`, then existing
Docker authentication. The key is supplied through `docker login
--password-stdin` only to `nvcr.io`; custom registries use their own Docker
credentials. The CI workflows also accept a `DSX_NVCR_KEY` login secret.
The builder's Docker login and Kubernetes pull secret are separate credentials
stores. For the four tasks above, the same configured NGC key supplies both
when the owned cache secret is selected.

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
