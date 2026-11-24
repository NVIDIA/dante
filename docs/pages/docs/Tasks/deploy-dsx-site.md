<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Deploy dsx-site Task

## Overview

`deploy-dsx-site` brings up a dsx-site simulator on the SSH target host. The
simulator has a VM topology, BMCs, DPF DPUs and InfraSim racks. The host
must be arm64. Run `validate-dsx-site-host` first.

The task does these steps:

1. Stage the embedded dsx-site assets and the inputs under `work_dir`.
2. If `host_container.enabled` is `true`, build the host container image when
   it is missing and start the container.
3. If `host_container.enabled` is `true` and `csc_host_image` is `nvke`, get
   the NVKE catalog artifacts on the host itself (`nvke-host-catalog.sh`),
   when the stages include `all`, `dante_topology_images` or `nvke_artifacts`.
   NVKE's package build needs podman 4 and GNU awk, which the Ubuntu 22.04
   container lacks. The task installs them from the host's apt sources when
   they are missing.
4. Run `dsx-site.sh` as root with the selected `stages`.

Some stages write a marker keyed by the asset SHA-256. A later run with the
same assets skips the work of these stages. The `acceptance` stage marks the
bring-up as complete.

The default stage list `all` runs these stages in order:

1. `baremetal_host`
2. `host_prerequisites`
3. `credentials`
4. `source`
5. `tools_and_runtime`
6. `baremetal_el2`
7. `native_el2`
8. `images`
9. `dante_topology_images`
10. `tpm_ca`
11. `topology`
12. `rack`
13. `ds9`
14. `acceptance`

Large artifacts come from the OCI repository in `registry`. If the registry
reports that an artifact does not exist, the host builds it. Any other
registry failure stops the run. With `artifact_publish: true`, the host pushes
the artifacts that it builds. The InfraSim (formerly StratumSim) source is
not public yet. If the registry does not have its image, set
`stratum_repository`, and `stratum_git_token` when the repository needs
credentials.

## Parameters

| Parameter | Type | Default | Required | Description |
|---|---|---|---|---|
| `skip` | boolean | `false` | No | Skip the dsx-site bring-up |
| `stages` | list of strings | `[]` (`all`) | No | Stages to run, in order. Empty runs every stage of `all` |
| `work_dir` | string | `/var/lib/dsx-site` | No | Host directory for the simulator state, the catalog cache, the outputs, the staged assets and the inputs |
| `operator` | string | `ubuntu` | No | Existing non-root host user that owns the VM daemon and the guests. Must be ubuntu when host_container.enabled is true |
| `host_kind` | string | `host` | No | `host` for an ordinary machine. `container` for a privileged systemd container whose large data must be under `work_dir`. An enabled host container sets `container` |
| `registry` | string | `""` | No | OCI repository prefix for dsx-site artifacts, for example `registry.example.com/team/dsx-site`. Empty builds every artifact on the host |
| `registry_user` | string | `""` | No | Registry user name. Environment alias `DSX_SITE_REGISTRY_USER` |
| `registry_token` | string (secret) | `""` | No | Registry token or password. Environment alias `DSX_SITE_REGISTRY_TOKEN` |
| `registry_tls_verify` | boolean | `true` | No | Verify the TLS certificate of the registry. Set `false` for a local plain-HTTP registry |
| `artifact_publish` | boolean | `false` | No | Push the artifacts that this run builds to `registry` |
| `git_token` | string (secret) | `""` | No | HTTPS token for private source repositories that a build needs. Environment alias `DSX_SITE_GIT_TOKEN` |
| `stratum_repository` | string | `""` | Only to build the InfraSim image | InfraSim (formerly StratumSim) source repository (HTTPS). Required when the registry does not have the InfraSim image; the build uses the commit in the dsx-site InfraSim lock |
| `stratum_git_token` | string (secret) | `""` | No | HTTPS token that can read the InfraSim repository and its private Cargo dependencies. Necessary only if the registry does not have the InfraSim image. Environment alias `DSX_SITE_STRATUM_GIT_TOKEN` |
| `ubuntu_snapshot_url` | string | `https://snapshot.ubuntu.com/ubuntu` | No | Ubuntu snapshot service base URL (apt mirror for the host) |
| `ubuntu_archive_url` | string | `http://archive.ubuntu.com/ubuntu` | No | Ubuntu archive base URL (apt mirror for amd64 guest images) |
| `ubuntu_ports_url` | string | `http://ports.ubuntu.com/ubuntu-ports` | No | Ubuntu ports archive base URL (apt mirror for arm64 guest images and single packages) |
| `debian_url` | string | `http://deb.debian.org/debian` | No | Debian archive base URL (DPU router image, BMC container build, arm64 iPXE package) |
| `infra_controller_archive_url` | string | `https://github.com/dsx-ai-factory/infra-controller/archive` | No | Base URL of infra-controller source archives (`<url>/<commit>.tar.gz`) for the BMC container build |
| `goproxy` | string | `https://proxy.golang.org` | No | Go module proxy for the Go toolchain and the Go builds |
| `cloud_image_url` | string | `https://cloud-images.ubuntu.com/releases/jammy/release-20261020/ubuntu-22.04-server-cloudimg-arm64.img` | No | Ubuntu 22.04 arm64 cloud image (qcow2) for the guest images |
| `cloud_image_sha256` | string | `e720ae083f93baae47ac9b76a096243fe1027f60998cf1127a47a74c880f64ed` | No | SHA-256 of `cloud_image_url` |
| `vmctl_repository` | string | `https://github.com/NVIDIA/vmctl.git` | No | vmctl source repository |
| `vmctl_library_repository` | string | `https://github.com/NVIDIA/vmctl-library.git` | No | vmctl-library source repository |
| `redfish_password` | string (secret) | `""` | No | 64 hexadecimal characters for the site BMCs. Empty generates one password for each simulator. Environment alias `DSX_SITE_REDFISH_PASSWORD` |
| `tpm_ca_key_file` | path | `""` | No | TPM manufacturer CA signing key (PEM). Used only with `tpm_ca_cert_file`; otherwise the simulator makes its own CA |
| `tpm_ca_cert_file` | path | `""` | No | TPM manufacturer CA certificate (PEM) that matches `tpm_ca_key_file`. The CA signs the EK and platform certificates of the hosts |
| `host_container.enabled` | boolean | `false` | No | Run every dsx-site stage in a privileged Ubuntu 22.04 systemd container on the host |
| `host_container.name` | string | `dsx-site-host` | No | Container name on the host |
| `host_container.image` | string | `localhost/dsx-site-host:22.04` | No | Image tag that the host builds from the embedded `Containerfile` |
| `host_container.base_image` | string | `docker.io/library/ubuntu:22.04@sha256:076e7bf82319619f28dd0aa9c02ab34b055ad37100395b4f49a2ffba04fb5e11` | No | Ubuntu 22.04 base image for the container build, pinned by digest |

The target host comes from the workflow's `ssh` settings. Relative
`tpm_ca_key_file` and `tpm_ca_cert_file` paths resolve from the directory of
the workspace YAML. The four dsx-site tasks share the site parameters. Give
each task the same values. The example workspace uses a YAML anchor for them.

## Example

```yaml
global:
  environment: noop
  block_on_exit: always
  visualizer:
    enabled: true
    host: 0.0.0.0
    port: 8888

ssh:
  ip_address: YOUR_DSX_SITE_HOST
  user: YOUR_REMOTE_USER
  ssh_key_path: /absolute/local/path/to/ssh-key

tasks:
  deploy-dsx-site:
    work_dir: /var/lib/dsx-site
    operator: ubuntu
    registry: registry.example.com/team/dsx-site
    host_container:
      enabled: true

workflows:
  deploy-dsx-site:
    - deploy-dsx-site
```

To run only some stages, set `stages`, for example `stages: [topology,
acceptance]`.

When you run DANTE in Docker, publish the Visualizer port, for example
`-p 127.0.0.1:8888:8888`. The complete example workspace is
`docs/examples/dsx/dsx-os-sim/dante.yaml` at the repository root.

## Results

| Field | Description |
|---|---|
| `assets_sha256` | SHA-256 of the staged asset archive |
| `stages` | Stages that the task ran; `[all]` when `stages` is empty |

In dry-run, the task records the staging, host container and script actions.
It does not connect to the host. `assets_sha256` is the real archive digest.
