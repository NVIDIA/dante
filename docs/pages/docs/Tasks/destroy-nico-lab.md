<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Destroy NICo Lab Task

## Overview

`destroy-nico-lab` performs explicitly selected cleanup. It can run the
upstream NICo cleaner, remove the generated lab worktree and authoritative
checkout, remove explicitly scoped Docker image tags, uninstall K3s, and remove
the registry container. The registry data volume is retained.

## Parameters

| Parameter | Type | Default | Required | Description |
|---|---|---|---|---|
| `skip` | boolean | `false` | No | Skip this task |
| `confirm` | boolean | `false` | Yes | Required destructive-action acknowledgement |
| `clean_nico` | boolean | `true` | No | Run `helm-prereqs/clean.sh`; set `false` when granular destroy tasks already cleaned the cluster |
| `source_path` | string | — | No | Authoritative unified checkout |
| `lab_source_path` | string | — | No | Generated lab worktree |
| `remove_source` | boolean | `false` | No | Remove the authoritative checkout after removing the generated worktree |
| `remove_images` | boolean | `false` | No | Remove Docker image tags under the exact repository prefix |
| `image_repository_prefix` | string | — | Required when `remove_images` is `true` | Repository prefix such as `spark-devtech1:5000/nico`; glob characters are rejected |
| `remove_build_cache` | boolean | `false` | No | Prune unused Docker builder cache records matching `build_cache_filter` |
| `build_cache_builder` | string | `dante-nico` | No | Remove this dedicated NICo Buildx builder and all cache it owns |
| `build_cache_filter` | string | `description~=nico\|infra-controller` | No | Docker BuildKit ownership filter; the default matches identifiable NICo and infra-controller cache descriptions |
| `sudo_password` | string | `ssh.password` | No | Optional sudo password used only for exact-path cleanup; may be supplied with `NICO_SUDO_PASSWORD` |
| `uninstall_k3s` | boolean | `false` | No | Run the official K3s uninstall script |
| `k3s_role` | string | `server` | No | `server` or `agent` |
| `remove_registry` | boolean | `false` | No | Remove the registry container |
| `registry_name` | string | `nico-registry` | No | Registry container name |
| `use_sudo` | boolean | `true` | No | Use `sudo` for K3s cleanup |

## Example

```yaml
tasks:
  destroy-nico-lab:
    confirm: true
    source_path: /opt/nico/infra-controller
    lab_source_path: /opt/nico/infra-controller-dante-lab
    remove_source: true
    remove_images: true
    image_repository_prefix: spark-devtech1:5000/nico
    remove_build_cache: true
    build_cache_filter: description~=nico|infra-controller
    uninstall_k3s: false
    remove_registry: false
```

## Output

The result identifies each cleanup action that completed and the number of
matching Docker image tags removed. Image cleanup is repository-scoped.
`remove_build_cache` removes only cache records matching the configured
ownership filter. Generic shared parent layers are retained when Docker cannot
attribute them to NICo. It does not remove tagged images, containers, volumes,
or networks.
