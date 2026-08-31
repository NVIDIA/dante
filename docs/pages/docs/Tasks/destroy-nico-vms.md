<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Destroy NICo VMs Task

## Overview

`destroy-nico-vms` removes the VM-backed managed hosts while preserving the
NICo control plane. Before removing VM state, it stops any DPU Packer and QEMU
image-build process tree owned by the same DANTE workspace. It then restores
the ConfigMaps, Deployments, replicas, strategies, pod templates, and optional
network resources captured before deployment; withdraws all five host network
exports; and runs
`vm stack down --force --remove-orphans` so resources owned by an older
revision of the same stack are also removed. After teardown is
attempted, it uses the still-present workspace-local executable to run
`vm setup --uninstall` and disables lingering only when the DANTE ownership
marker proves this workspace enabled it. It never reinstalls or restarts a
missing daemon during destroy. It then removes the complete DANTE VM working
directory.
This deletes the workspace-local `vm` binary, embedded assets, VM state,
images, logs, and mkosi cache so a later install and deploy start from a clean
DANTE workspace.

Restoring the captured NICo site ConfigMap also removes any test-only insecure
discovery setting or `networks.nico-local-bmc-underlay` table that deploy added,
while preserving values that existed before the task.

Cleanup is best effort across phases. A missing Kubernetes connection does not
prevent network withdrawal or VM destruction, and an earlier cleanup failure
does not prevent later phases from running. A failed image-build process cleanup
or a missing or stopped daemon is reported but does not prevent stack, daemon,
lingering, or workspace cleanup from being attempted. The task still returns an
error when any phase cannot be completed. The workspace is removed even after
an earlier phase failure so a later install receives a fresh binary and state
directory. If no complete DANTE snapshot exists, Kubernetes resources are left
unchanged instead of applying a guessed fallback configuration.

## Parameters

| Parameter | Type | Default | Required | Description |
| --- | --- | --- | --- | --- |
| `skip` | boolean | `false` | No | Skip VM destruction. |
| `working_directory` | string | None | Yes | Absolute remote NICo VM workspace containing the executable and state. |
| `kubeconfig_path` | string | Empty | No | Remote kubeconfig used to restore NICo Multus state. If unavailable, non-Kubernetes cleanup continues and the task reports incomplete cleanup. |
| `kubectl_path` | string | `/snap/microk8s/current/kubectl` | No | Remote kubectl executable. |
| `sudo_password` | string | `ssh.password` | No | Password used for host bridge cleanup. Passwordless sudo is used when empty. |

## Example

```yaml
tasks:
  destroy-nico-vms:
    working_directory: /home/username1/nico/vm
    kubeconfig_path: /home/username1/.kube/config
```

No confirmation switch is provided: selecting this task is the explicit
instruction to destroy the managed-host VM stack.

## Output

The result records whether the stack, exported networks, NICo-specific Multus
attachments, user daemon, and DANTE workspace were removed successfully. The
generic Multus addon remains owned by the MicroK8s lifecycle.
