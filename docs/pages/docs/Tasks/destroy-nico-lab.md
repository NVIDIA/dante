<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Destroy NICo Lab Task

## Overview

`destroy-nico-lab` performs explicitly selected cleanup. It can run the
upstream NICo cleaner, remove the generated lab worktree, uninstall K3s, and
remove the registry container. The registry data volume is retained.

## Parameters

| Parameter | Type | Default | Required | Description |
|---|---|---|---|---|
| `skip` | boolean | `false` | No | Skip this task |
| `confirm` | boolean | `false` | Yes | Required destructive-action acknowledgement |
| `clean_nico` | boolean | `true` | No | Run `helm-prereqs/clean.sh`; set `false` when granular destroy tasks already cleaned the cluster |
| `source_path` | string | — | No | Authoritative unified checkout |
| `lab_source_path` | string | — | No | Generated lab worktree |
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
    uninstall_k3s: false
    remove_registry: false
```

## Output

The result identifies each cleanup action that completed.
