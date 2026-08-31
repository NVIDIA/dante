<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Validate NICo Build Host Task

## Overview

`validate-nico-build-host` checks the unified NICo checkout, operating system,
architecture, required commands, and free disk space before a build starts.
The default command check requires Git, Make, Docker, and Helmfile. DANTE does
not install these host-owned tools.

The full deploy workflow runs `checkout-nico-source` before this task, so Git
must already be installed for the checkout itself. This task checks command
presence; the later VM deployment additionally requires `docker info` and
`docker buildx version` to succeed as the configured SSH user.

## Ubuntu 22.04 and 24.04 host bootstrap

Log in as the same non-root user DANTE will use over SSH. Install Git, Make,
Snap, SSH, and Docker Engine from Docker's official Ubuntu apt repository:

```bash
sudo apt-get update
sudo apt-get install -y ca-certificates curl git make openssh-server snapd
sudo install -m 0755 -d /etc/apt/keyrings
sudo curl -fsSL https://download.docker.com/linux/ubuntu/gpg \
  -o /etc/apt/keyrings/docker.asc
sudo chmod a+r /etc/apt/keyrings/docker.asc

sudo tee /etc/apt/sources.list.d/docker.sources >/dev/null <<EOF
Types: deb
URIs: https://download.docker.com/linux/ubuntu
Suites: $(. /etc/os-release && echo "${UBUNTU_CODENAME:-$VERSION_CODENAME}")
Components: stable
Architectures: $(dpkg --print-architecture)
Signed-By: /etc/apt/keyrings/docker.asc
EOF

sudo apt-get update
sudo apt-get install -y \
  docker-ce docker-ce-cli containerd.io docker-buildx-plugin docker-compose-plugin
sudo systemctl enable --now ssh docker
sudo usermod -aG docker "$USER"
```

Log out completely and reconnect before running the checks below. The Docker
group is root-equivalent; rootless Docker is also acceptable when both Docker
checks work for the configured SSH user.

```bash
command -v git
command -v make
command -v docker
command -v snap
command -v helmfile
helmfile --version
docker info >/dev/null
docker buildx version
df -h "$HOME"
```

The filesystem containing `source_path` must meet `minimum_disk_gb`, which is
150 GB in the canonical NICo workspace. Installing the command alone is not
enough: Docker daemon access and Buildx are exercised later in the workflow.

## Parameters

| Parameter | Type | Default | Required | Description |
|---|---|---|---|---|
| `skip` | boolean | `false` | No | Skip this task |
| `source_path` | string | — | Yes | Unified `infra-controller` checkout |
| `minimum_disk_gb` | integer | `150` | No | Minimum free build-filesystem space |
| `require_linux` | boolean | `true` | No | Require a Linux host |
| `commands` | list of strings | `git`, `make`, `docker`, `helmfile` | No | Required host commands |

## Example

```yaml
tasks:
  validate-nico-build-host:
    source_path: /opt/nico/infra-controller
    minimum_disk_gb: 150
```

## Output

The result records the operating system, architecture, free disk space, and
commands found.
