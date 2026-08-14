<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Deploy NICo K3s Task

## Overview

`deploy-nico-k3s` installs the current host as a K3s server or agent. An agent
accepts a token file, never a raw token in workflow YAML.

## Parameters

| Parameter | Type | Default | Required | Description |
|---|---|---|---|---|
| `skip` | boolean | `false` | No | Skip this task |
| `role` | string | `server` | No | `server` or `agent` |
| `server_url` | string | — | Agent | K3s server URL |
| `token_file` | string | — | Agent | Local K3s token file |
| `node_ip` | string | — | No | Advertised node address |
| `version` | string | — | No | Pinned K3s version |
| `install_script_url` | string | `https://get.k3s.io` | No | Installer URL |
| `install_script_path` | string | — | No | Pre-downloaded installer |
| `disable` | list of strings | Empty | No | Packaged components to disable |
| `use_sudo` | boolean | `true` | No | Install with `sudo` |
| `kubeconfig_output` | string | — | Server only | Copied kubeconfig path |

## Example

```yaml
tasks:
  deploy-nico-k3s:
    role: server
    node_ip: 192.0.2.10
    disable: [servicelb, traefik]
    kubeconfig_output: ./kubeconfig.yaml
```

## Output

The result records the role, server URL, kubeconfig path, and server token-file
location.
