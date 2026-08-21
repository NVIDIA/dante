<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Destroy NICo VMs Task

## Overview

`destroy-nico-vms` removes the VM-backed managed hosts while preserving the
NICo control plane. It restores the ConfigMaps, Deployments, replicas,
strategies, pod templates, and optional network resources captured before
deployment; withdraws all five host network exports; disables Multus only when
DANTE installed it; and runs `vm stack down --force`.

Cleanup is best effort across phases. A missing Kubernetes connection does not
prevent network withdrawal or VM destruction, and an earlier cleanup failure
does not prevent later phases from running. The task still returns an error
when any phase cannot be completed, leaving its phase markers and snapshot for
a safe retry.

## Parameters

| Parameter | Type | Default | Required | Description |
| --- | --- | --- | --- | --- |
| `skip` | boolean | `false` | No | Skip VM destruction. |
| `working_directory` | string | None | Yes | Absolute remote NICo VM workspace containing the executable and state. |
| `kubeconfig_path` | string | Empty | No | Remote kubeconfig used to restore NICo Multus state. If unavailable, non-Kubernetes cleanup continues and the task reports incomplete cleanup. |
| `kubectl_path` | string | `/snap/microk8s/current/kubectl` | No | Remote kubectl executable. |
| `sudo_password` | string | `ssh.password` | No | Password used for Multus and host bridge cleanup. Passwordless sudo is used when empty. |

## Example

```yaml
tasks:
  destroy-nico-vms:
    working_directory: /home/devtech1/nico/vm
    kubeconfig_path: /home/devtech1/.kube/config
```

No confirmation switch is provided: selecting this task is the explicit
instruction to destroy the managed-host VM stack.

## Output

The result records whether the stack, exported networks, and DANTE-owned
Multus state were removed successfully.
