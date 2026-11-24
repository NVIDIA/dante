<!-- SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved. -->
<!-- SPDX-License-Identifier: Apache-2.0 -->

# install-ncpdk-tools

## Overview

Installs the tools of the NVIDIA Control Plane Deployment Kit (NCPDK) on the
workflow's SSH target, the host that later runs deployctl:

- Checks out the NCPDK repository at one full commit.
- Verifies that the checkout's `imports.yaml` imports the expected
  `dsx-ansible-collections` commit. The commit is the pin. When the import also
  carries the collection's `CHANGELOG.md`, its newest release must equal
  `collections_release`; NCPDK's import can leave the CHANGELOG out, and then the
  release is taken from the commit. A mismatch stops the task before anything is
  built.
- Gets deployctl at the configured release tag or commit. NCPDK does not pin a
  deployctl release, so the version is a required setting. deployctl is an
  artifact catalog entry: the task pulls it from `registry` when the registry
  has it, and otherwise builds it from its own project with `make build`. See
  [Artifact catalog](#artifact-catalog).
- Gets the SBOM materializer image (`build_materializer`), also a catalog
  entry. The build uses the checkout's `dsx-sbom/argocd/docker/Dockerfile` as
  it is, with the `dsx-sbom` tree as the build context, and saves the image as
  an archive. `render-ncpdk-site` loads it.
- Creates the DSX Ansible Collection's virtual environment with `uv sync --group
  dev` on the configured Python version and installs the collection's pinned Ansible dependencies from its
  `requirements.yml`.

The result names the paths that later tasks use: the collection source for
`spec.dsxCollectionSource`, the OSS common-services blueprint, and the
deployctl binary. A rerun fetches the same commits again and reuses the
virtual environment.

## Requirements

- The workspace SSH connection. The SSH user must be able to write `dir`.
- `git` and `python3` on the target, and `uv`, `kubectl` and `helm` from the
  host or from `host_tools`. Passwordless `sudo` when `host_tools` is set or
  when `dir`'s parent belongs to root. To build deployctl: `make` and
  Go 1.26 or later. To build the materializer image: Docker, and access to the
  images that the Dockerfile names (`deployctl_image` sets the deployctl one).
  With `registry`: `podman`. See [Host tools](#host-tools).
- Read access from the target to the NCPDK repository, and to the deployctl
  repository when the task builds deployctl (no `registry`, or the registry
  lacks it). For a private
  `https://` repository, set `ncpdk_git_token` or `deployctl_git_token`.
- Network access for the build's downloads: Go modules (`go_proxy` selects a
  mirror), Python packages (`uv_index` selects a mirror) and the Ansible
  collections that the DSX Ansible Collection's `requirements.yml` pins.

## Parameters

| Parameter | Type | Default | Required | Description |
| --- | --- | --- | --- | --- |
| `skip` | boolean | `false` | No | Skip the installation. |
| `dir` | string | `/var/lib/dante/ncpdk` | No | Absolute directory on the target for the NCPDK checkout and the deployctl build. |
| `ncpdk_repository` | string | — | Yes | NCPDK Git repository URL (`https://`, `ssh://`, `file://` or `git@host:`). |
| `ncpdk_ref` | string | — | Yes | Full 40-character NCPDK commit. |
| `collections_release` | string | `3.1.3` | No | DSX Ansible Collection release the checkout must import. |
| `collections_commit` | string | `081d76d16f301799446fde2f384861a23b9ad9df` | No | `dsx-ansible-collections` commit the checkout's `imports.yaml` must record. |
| `deployctl_repository` | string | — | Yes | deployctl Git repository URL. |
| `deployctl_version` | string | — | Yes | deployctl release tag or commit to build. |
| `python_version` | string | `3.12` | No | Python version uv uses for the collection environment. Left unpinned, uv takes the newest Python it finds. |
| `go_proxy` | string | — | No | Go module proxy URL for the deployctl build. |
| `uv_index` | string | — | No | Python package index URL for the collection environment. |
| `host_tools` | list | `[]` | No | Commands to link into `/usr/local/bin` unless the host already has a command there, each with `name`, `url` (`https://`), `sha256`, `archive` (empty, `tar` or `tree`) and `member`. |
| `ncpdk_git_token` | string | — | No | Secret. HTTPS token for a private NCPDK repository. Also read from `NCPDK_GIT_TOKEN`. |
| `ncpdk_git_user` | string | `oauth2` | No | User name sent with `ncpdk_git_token`. |
| `deployctl_git_token` | string | — | No | Secret. HTTPS token for a private deployctl repository. Also read from `DEPLOYCTL_GIT_TOKEN`. |
| `deployctl_git_user` | string | `x-access-token` | No | User name sent with `deployctl_git_token`. |
| `build_materializer` | boolean | `true` | No | Get the SBOM materializer image from the checkout's dsx-sbom Dockerfile. |
| `deployctl_image` | string | — | No | The Dockerfile's `DEPLOYCTL_IMAGE` build argument. Empty keeps the Dockerfile's own pin. Needs `build_materializer`. |
| `registry` | string | — | No | OCI repository prefix of the artifact catalog, as `deploy-dsx-site`'s `registry`. Empty builds both artifacts on the host. |
| `registry_user`, `registry_token` | string | — | No | Registry login. Also read from `DSX_SITE_REGISTRY_USER` and `DSX_SITE_REGISTRY_TOKEN` (secret). |
| `registry_tls_verify` | boolean | `true` | No | Verify the registry's TLS certificate. |
| `artifact_publish` | boolean | `false` | No | Push the artifacts this run builds to `registry`. |

## Host tools

Each `host_tools` entry is a pinned download. The task fetches it, checks its
SHA-256, keeps it under `dir/tools/<name>` and links `/usr/local/bin/<name>` to
it. `archive` says what the download is:

- empty: the binary itself;
- `tar`: a tar archive, of which `member` is the binary;
- `tree`: a tar archive unpacked whole, for a toolchain such as Go, with
  `member` the binary inside it (`go/bin/go`).

When `/usr/local/bin/<name>` exists and the task did not create it, the task
keeps the host's command and reports it as `present`. A link the task made is
kept while its checksum matches (`kept`) and replaced when the pin changes
(`linked`). The task installs the tools one at a time: a failed download or
checksum stops it before that tool is linked, and the tools linked before it
stay, recorded for `destroy-ncpdk-tools`. A rerun continues.

The tokens reach `git` through an askpass helper in the remote environment.
They never appear in a URL, a command line, a log or the result. A token with
a repository that is not `https://` is refused.

## Artifact catalog

deployctl and the materializer image use the catalog of `deploy-dsx-site`:
each artifact is one file in a one-layer OCI image, tagged from its inputs.

| Artifact | Tag | File |
| --- | --- | --- |
| `deployctl` | `deployctl_version`, a hash of `deployctl_repository` and the host architecture | the binary, installed as `dir/deployctl/bin/deployctl` |
| `ncpdk-materializer` | the NCPDK commit, a hash of `deployctl_image` and the host architecture | `docker save` archive of `dante-ncpdk-materializer:<tag>` |

With `registry`, the task pulls the artifact. When the registry reports it
missing, the task builds it, and with `artifact_publish` pushes the build. Any
other registry error stops the task. Without `registry`, the task builds both.
A file already in `dir/catalog` is used as it is.

## Results

| Field | Description |
| --- | --- |
| `ncpdk_dir`, `ncpdk_commit` | The NCPDK checkout and its commit. |
| `collections_dir` | The `dsx-ansible-collections` folder; deployctl runs from here. |
| `collection_source` | The collection folder for `spec.dsxCollectionSource`. |
| `blueprint` | The OSS common-services blueprint for `spec.blueprint`. |
| `collections_release`, `collections_commit` | The verified collection release and commit. |
| `release_check` | `changelog` when the imported CHANGELOG confirmed the release, or `commit` when the commit pin is the only evidence. |
| `deployctl_path`, `deployctl_version` | The deployctl binary and the version it reports. |
| `materializer_image`, `materializer_archive` | The materializer image's local name and its archive on the target, for `render-ncpdk-site`. |
| `ansible_core_version`, `python_version` | The ansible-core and Python versions in the collection environment. |
| `host_tools` | Per configured tool: `linked`, `kept` or `present`. |
| `validation` | `installed`, or `dry-run`. |

## Example

```yaml
global:
  block_on_exit: always
  visualizer:
    enabled: true
    host: 0.0.0.0
    port: 8888

tasks:
  install-ncpdk-tools:
    ncpdk_repository: https://git.example.com/ncpdk.git
    ncpdk_ref: <40-character NCPDK commit>
    deployctl_repository: https://github.com/NVIDIA/deployctl.git
    deployctl_version: <deployctl release tag or commit>
    registry: registry.example.com/team/dsx-site

workflows:
  install-ncpdk-tools:
    - install-ncpdk-tools
```

## Teardown

The task records what it makes in `dir/.dante-ncpdk-tools.json`: its folders,
and the `/usr/local/bin` links it made. A folder that exists without being in
the record stops the task before it changes anything.
[destroy-ncpdk-tools](destroy-ncpdk-tools.md) removes them from that record.

## Dry run

With `global.exec_mode: dry-run` the task validates the configuration and
reports the planned paths with `validation: dry-run`. It does not connect to
the target or fetch anything.
