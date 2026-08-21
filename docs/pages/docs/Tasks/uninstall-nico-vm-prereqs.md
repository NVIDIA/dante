<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Uninstall NICo VM Prerequisites Task

## Overview

`uninstall-nico-vm-prereqs` forcefully removes the apt packages installed by
`install-nico-vm-prereqs`, including Packer, Go, Just, QEMU, and the supporting
host utilities. It also removes the HashiCorp apt source, the DANTE-owned
AppArmor and udev policy for the selected UID, current device ACLs, and the
entire configured working directory.

The task deliberately does not run `apt autoremove`, and it has no confirmation
parameter. Selecting this task is the explicit instruction to perform cleanup.
Run `destroy-nico-vms` first when VM or network state may still exist.

## Parameters

| Parameter | Type | Default | Required | Description |
| --- | --- | --- | --- | --- |
| `skip` | boolean | `false` | No | Skip prerequisite removal. |
| `working_directory` | string | None | Yes | Absolute remote NICo VM workspace deleted recursively by this task. Broad paths are rejected. |
| `runtime_user_id` | integer | `0` | No | UID whose AppArmor, udev, KVM, and vhost-vsock configuration is removed. Zero uses the SSH user's UID. |
| `sudo_password` | string | `ssh.password` | No | Password used for apt and host-policy cleanup. Passwordless sudo is used when empty. |

## Example

```yaml
tasks:
  uninstall-nico-vm-prereqs:
    working_directory: /home/devtech1/nico/vm
    runtime_user_id: 0
```

## Output

The result records whether package removal and workspace deletion completed.
