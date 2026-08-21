<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Install NICo VM Prerequisites Task

## Overview

`install-nico-vm-prereqs` prepares the configured SSH host to run the 12-VM
NICo managed-host lab. It installs the VM runtime and image-build dependencies
with `apt`, installs Packer from HashiCorp's apt repository, and places the
`vm` executable at `<working_directory>/bin/vm`. It never writes
`/usr/local/bin/vm`.

The supported host is Ubuntu x86_64 with KVM for the x86 guests and QEMU TCG
for the emulated ARM64 DPU guests. An ARM64 DGX Spark cannot host this stack.

The task also installs DANTE-owned AppArmor and udev rules for the exact
workspace-local executable, grants the selected non-root user access to KVM
and vhost-vsock, and finishes by running `vm doctor`. A failed doctor check is
logged and fails the task. Packer, OVMF and AAVMF firmware, the compatible
iPXE virtio ROM, QEMU's AArch64 system emulator, and the AArch64 cross compiler
are required because VM and PXE builds are mandatory.

## Parameters

| Parameter | Type | Default | Required | Description |
| --- | --- | --- | --- | --- |
| `skip` | boolean | `false` | No | Skip prerequisite installation. |
| `working_directory` | string | None | Yes | Absolute remote directory containing the executable, embedded assets, build outputs, and VM state. It must be a narrow path such as `/home/devtech1/nico/vm`. |
| `local_vm_binary_path` | string | Empty | Conditional | Operator-local `vm` executable streamed to the SSH host. Configure at most one binary source. |
| `remote_vm_binary_path` | string | Empty | Conditional | Existing executable on the SSH host copied into the working directory. Configure at most one binary source. |
| `remote_vm_source_path` | string | Empty | Conditional | Existing source checkout on the SSH host built with `go build ./cmd/vm`. Configure at most one binary source. |
| `vm_binary_sha256` | string | Empty | No | Expected SHA-256 digest verified after the executable is staged or built. |
| `runtime_user_id` | integer | `0` | No | Non-root UID granted KVM and vhost-vsock access. Zero uses the SSH user's UID. |
| `sudo_password` | string | `ssh.password` | No | Password used for apt and host-policy changes. Passwordless sudo is used when empty. |

Exactly one binary source is required during normal execution. Dry-run mode
allows it to be omitted so the lifecycle can be inspected without a local or
remote artifact.

## Installed packages

The apt-managed set includes x86 and ARM QEMU, qemu-img, qemu-user-static,
iPXE, OVMF, AAVMF, the AArch64 cross compiler, networking tools, OpenSSH, ACL,
AppArmor, WireGuard, xorriso, Go, Just, Make, jq, and supporting host utilities.
Packer is installed from the HashiCorp apt repository.

## Example

Build `vm` from a checkout already present on the remote host:

```yaml
tasks:
  install-nico-vm-prereqs:
    working_directory: /home/devtech1/nico/vm
    remote_vm_source_path: /home/devtech1/src/vm
    runtime_user_id: 0
```

Alternatively, stream a controller-local executable:

```yaml
tasks:
  install-nico-vm-prereqs:
    working_directory: /home/devtech1/nico/vm
    local_vm_binary_path: /absolute/path/to/build/bin/vm
```

## Output

The result records the working directory, exact executable path, source kind,
SHA-256 digest, reported `vm` version, effective runtime UID, complete
`vm doctor` output, and readiness status.
