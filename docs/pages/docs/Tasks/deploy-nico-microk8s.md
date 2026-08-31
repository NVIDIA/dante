<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Deploy NICo MicroK8s Task

## Overview

`deploy-nico-microk8s` connects to the configured NICo host over SSH and
installs or reuses a host-level MicroK8s cluster. It configures the snap,
containerd registry trust, kube-proxy, required kernel settings, DNS and
hostpath-storage addons, and the generic Multus secondary-networking
prerequisite. It waits for the Multus DaemonSet and host CNI configuration
before reporting the cluster ready. The task also creates the kubeconfig and
the `kubectl` and `helm` entrypoints used by the upstream NICo installers.

The selected Spark must be dedicated to this Dante-owned MicroK8s cluster.
MicroK8s does not provide disposable named profiles.

## Ubuntu prerequisite

The task installs MicroK8s when `install_if_missing: true`, as it is in the
generated NICo workspace, but it requires Ubuntu's `snap` command to exist. On
a minimal Ubuntu 22.04 or 24.04 target, install and verify Snap first:

```bash
sudo apt-get update
sudo apt-get install -y snapd
command -v snap
```

Do not preinstall MicroK8s for a new DANTE-owned target. The generated workflow
installs the configured channel, then configures registry trust, networking,
addons, kubeconfig, `kubectl`, and Helm consistently. The configured SSH user
must have passwordless sudo for key-only operation, or a protected sudo
password must be available to the task.

## Parameters

| Parameter | Type | Default | Required | Description |
|---|---|---|---|---|
| `skip` | boolean | `false` | No | Skip this task |
| `install_if_missing` | boolean | `false` | No | Install MicroK8s from the configured snap channel when absent |
| `channel` | string | `1.32/stable` | No | MicroK8s snap channel |
| `restart_existing` | boolean | `false` | No | Restart an already-running MicroK8s installation before validation |
| `bridge_netfilter` | boolean | `true` | No | Persist bridge netfilter and IPv4 forwarding settings on the host |
| `proxy_mode` | string | `iptables` | No | Configure MicroK8s kube-proxy as `iptables`, `nftables`, or `ipvs` |
| `enable_dns` | boolean | `true` | No | Enable the MicroK8s DNS addon |
| `enable_hostpath_storage` | boolean | `true` | No | Enable the MicroK8s hostpath storage addon |
| `ensure_schedulable` | boolean | `true` | No | Remove control-plane `NoSchedule` taints for a single-node NICo lab |
| `insecure_registries` | list | Empty | No | HTTP registries trusted by MicroK8s containerd |
| `kubeconfig_path` | string | `~/.kube/config` | No | Remote kubeconfig used by NICo commands |
| `wait_timeout_seconds` | integer | `600` | No | Startup and node-ready timeout |

## Example

```yaml
tasks:
  deploy-nico-microk8s:
    install_if_missing: true
    channel: 1.32/stable
    bridge_netfilter: true
    proxy_mode: iptables
    enable_dns: true
    enable_hostpath_storage: true
    ensure_schedulable: true
    kubeconfig_path: /home/username1/.kube/config
    insecure_registries:
      - nico-host-1:5000
```

Use a hostname or address that resolves from the Spark host and its pods. The
task writes registry host configuration under the MicroK8s snap data directory
and restarts MicroK8s only when registry trust or kube-proxy arguments change.

## Output

The result records the snap channel, container runtime, kubeconfig path, and
cluster status. Successful completion also guarantees that Multus is ready for
later NICo-specific `NetworkAttachmentDefinition` resources.
