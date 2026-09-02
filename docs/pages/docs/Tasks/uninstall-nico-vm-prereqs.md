<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Uninstall NICo VM Prerequisites Task

## Overview

`uninstall-nico-vm-prereqs` removes direct apt packages introduced by
`install-nico-vm-prereqs`. Packages that existed before DANTE are retained.
Before optionally deleting the workspace, it delegates safe,
idempotent removal of the per-user daemon to the workspace-local
`vm setup --uninstall` command. It also removes the HashiCorp apt source, the
DANTE-owned AppArmor and udev policy for the selected UID, current device ACLs,
AArch64 daemon CPU-affinity drop-in and group-refresh launcher, and, when
`remove_vm_dir` is true, the configured working directory. If DANTE added the
runtime account to the `kvm` group, the task removes that membership using its
ownership marker; pre-existing `kvm` membership is preserved. If the workspace
has a valid DANTE user-lingering ownership marker, the task disables lingering
and removes the marker; pre-existing operator-managed lingering remains enabled.
A successful `destroy-nico-vms` normally performs the daemon and lingering
cleanup first. Both tasks retain the VM directory by default so cached images
survive a complete deploy-and-destroy workflow.

If the daemon unit remains but the workspace-local executable is missing, the
task fails instead of directly deleting or disabling a potentially customized
user service. Restore the matching executable and retry so `vm` can validate
its managed-unit contract.

The task deliberately does not run `apt autoremove`, and it has no confirmation
parameter. Selecting this task is the explicit instruction to perform cleanup.
Run `destroy-nico-vms` first when VM or network state may still exist.

Package ownership is recorded before installation in a validated sibling file
derived from `working_directory`, allowing it to survive the destroy task's
workspace cleanup. Before real removal, the task simulates apt's plan and
fails if apt would remove any package outside that ownership marker. If no
marker exists, host packages are left unchanged. `udev`, `util-linux`,
`ca-certificates`, and `iproute2` are never recorded and remain acceptable host
leakage because removing them can disrupt unrelated system software.

## Parameters

| Parameter | Type | Default | Required | Description |
| --- | --- | --- | --- | --- |
| `skip` | boolean | `false` | No | Skip prerequisite removal. |
| `working_directory` | string | None | Yes | Absolute remote NICo VM workspace managed by this task. Broad paths are rejected. |
| `remove_vm_dir` | boolean | `false` | No | Remove the VM workspace and cached images after prerequisite cleanup. |
| `runtime_user_id` | integer | `0` | No | UID whose AppArmor, udev, KVM, and vhost-vsock configuration is removed. Zero uses the SSH user's UID. |
| `sudo_password` | string | `ssh.password` | No | Password used for apt and host-policy cleanup. Passwordless sudo is used when empty. |

## Example

```yaml
tasks:
  uninstall-nico-vm-prereqs:
    working_directory: /home/username1/nico/vm
    remove_vm_dir: false
    runtime_user_id: 0
```

## Output

The result records whether user-daemon removal, package removal, and requested
workspace deletion completed. Owned user-lingering cleanup is part of
successful prerequisite removal even when the workspace is retained.
