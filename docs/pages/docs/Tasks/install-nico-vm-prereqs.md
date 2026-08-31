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

By default the executable is the Linux artifact matching the SSH target host's
architecture, built from DANTE's vendored `src/vm` source while constructing
the DANTE container. DANTE detects the target architecture and streams the
matching artifact over its SSH connection, so the controller and target may
use different architectures and the target does not need a vm source checkout.
Explicit controller-local, remote-binary, and remote-source inputs remain
available as development overrides.

Supported hosts are Ubuntu x86_64 and ARM64. Native guest architectures use
KVM; cross-architecture guests use QEMU TCG. Cross-architecture image
construction is substantially slower because it uses TCG. After installing
`qemu-user-static`, the task restarts `systemd-binfmt` and requires an enabled
handler for the foreign architecture with the fix-binary flag and a valid
interpreter: `qemu-aarch64` on x86_64 hosts and `qemu-x86_64` on ARM64 hosts.
This registration lets Docker Buildx execute both image build target platforms
on either supported host architecture.

## Hardware and kernel prerequisites

DANTE installs the software dependencies, but it cannot add hardware
virtualization or missing host-kernel support. On Ubuntu 22.04 or 24.04, verify
them before starting the full workflow. If the target is itself a VM, first
enable nested virtualization in its hypervisor.

```bash
test -c /dev/kvm
sudo modprobe vhost_vsock
test -c /dev/vhost-vsock
```

Both device tests must succeed. The task itself reloads `vhost_vsock`, grants
the selected runtime user access to both devices, installs QEMU user emulation,
and refreshes the cross-architecture binfmt registrations. Use a generated
workspace with `--no-vm-lifecycle` when the devices cannot be provided; that
reduced graph does not validate the 12-VM fleet.

The SSH user must also be able to perform host changes. With key-only SSH,
verify passwordless sudo before invoking DANTE:

```bash
sudo -n true
```

For password authentication, the protected SSH password is the default sudo
password. Never place it in workflow YAML or a command line.

## Hardware and kernel prerequisites

DANTE installs the software dependencies, but it cannot add hardware
virtualization or missing host-kernel support. On Ubuntu 22.04 or 24.04, verify
them before starting the full workflow. If the target is itself a VM, first
enable nested virtualization in its hypervisor.

```bash
test -c /dev/kvm
sudo modprobe vhost_vsock
test -c /dev/vhost-vsock
```

Both device tests must succeed. The task itself reloads `vhost_vsock`, grants
the selected runtime user access to both devices, installs QEMU user emulation,
and refreshes the cross-architecture binfmt registrations. Use a generated
workspace with `--no-vm-lifecycle` when the devices cannot be provided; that
reduced graph does not validate the 12-VM fleet.

The SSH user must also be able to perform host changes. With key-only SSH,
verify passwordless sudo before invoking DANTE:

```bash
sudo -n true
```

For password authentication, the protected SSH password is the default sudo
password. Never place it in workflow YAML or a command line.

The task also installs DANTE-owned AppArmor and udev rules for the exact
workspace-local executable, grants the selected non-root user access to KVM
and vhost-vsock, and enables systemd user lingering for the SSH user before
running `vm setup` without sudo to install and start the per-user
`vm-daemon.service`. On ARM64 hosts, `runtime_user_id` must identify that SSH
user. DANTE ensures the account is a member of the `kvm` group, recording an
ownership marker only when it adds the membership. This group-based access is
stable across KVM device-change events, unlike a device ACL that udev may
briefly replace while QEMU performs consecutive host-CPU probes.

On ARM64 hosts, DANTE first launches a paused, diskless one-vCPU KVM probe on
every online CPU available to the SSH user. Both these probes and the daemon
launcher refresh the process group list from the host account database while
retaining the user's normal primary group. This lets an existing
`systemd --user` manager acquire newly configured `kvm` membership without a
logout or reboot. Successful cores are grouped by their ARM MIDR, and DANTE
selects the largest homogeneous group, using the group's total CPU capacity as
the tie-breaker. It then writes the selected CPUs to the DANTE-owned
`vm-daemon.service.d/50-dante-kvm-affinity.conf` drop-in as `CPUAffinity=`.
This keeps the daemon and newly launched QEMU children on one compatible ARM
CPU class while preserving all usable cores in that class. The same drop-in
starts the service through the managed `vm-daemon-kvm-launcher` and uses
`KillMode=process`. The launcher supervises the nested group-refresh processes
and forwards service termination to their process group; daemonized QEMU guests
retain the existing behavior of surviving a daemon restart. The selected group
is also probed together before the daemon starts. After startup, DANTE locates
the actual `vm daemon` descendant and verifies its CPU affinity, restored
primary group, and effective `kvm` supplementary group. Failure on every
allowed core, failure of the selected group, or a daemon runtime mismatch stops
the task; the affinity preflight never treats TCG as a successful native ARM
KVM result.

The task prints the setup output and requires the exact
confirmation `User lingering: enabled (<username>)`, then verifies that the
daemon is active before finishing with `vm doctor`. A failed lingering,
KVM affinity, daemon, or doctor check fails the task. The DANTE-owned affinity
drop-in and launcher are removed by `uninstall-nico-vm-prereqs` after
`vm setup --uninstall` removes the managed base unit. If DANTE added the SSH
user to `kvm`, uninstall also removes that membership; pre-existing membership
is preserved.
Packer, OVMF and AAVMF firmware, the compatible iPXE virtio ROM, QEMU's
AArch64 system emulator, and the AArch64 cross compiler are required because
VM and PXE builds are mandatory.

When DANTE changes lingering from disabled to enabled, it records ownership in
`<working_directory>/state/dante-user-linger-enabled`. Repeated install and
deploy operations retain that marker. Pre-existing lingering is left
unowned, so cleanup will not disable an operator-managed setting.

## Parameters

| Parameter | Type | Default | Required | Description |
| --- | --- | --- | --- | --- |
| `skip` | boolean | `false` | No | Skip prerequisite installation. |
| `working_directory` | string | None | Yes | Absolute remote directory containing the executable, embedded assets, build outputs, and VM state. It must be a narrow path such as `/home/username1/nico/vm`. |
| `local_vm_binary_path` | string | DANTE-container-bundled `vm` | No | Controller-local `vm` executable overriding the bundled artifact. Configure at most one override source. |
| `remote_vm_binary_path` | string | Empty | No | Existing executable on the SSH host overriding the bundled artifact. Configure at most one override source. |
| `remote_vm_source_path` | string | Empty | No | Existing source checkout on the SSH host overriding the bundled artifact and built with `go build ./cmd/vm`. Configure at most one override source. |
| `vm_binary_sha256` | string | Empty | No | Expected SHA-256 digest verified after the executable is staged or built. |
| `runtime_user_id` | integer | `0` | No | Non-root UID granted KVM and vhost-vsock access. Zero uses the SSH user's UID. |
| `sudo_password` | string | `ssh.password` | No | Password used for apt and host-policy changes. Passwordless sudo is used when empty. |

With no override, the task uses
`/dante/src/nico-vm-tools/linux-<target-architecture>/vm` from the DANTE
runtime image. `DANTE_NICO_VM_TOOLS_DIR` may point local development runs at
an equivalent generated artifact directory.

## Installed packages

The apt-managed set includes x86 and ARM QEMU, qemu-img, qemu-user-static,
iPXE, OVMF, AAVMF, the AArch64 cross compiler, networking tools, OpenSSH, ACL,
AppArmor, WireGuard, xorriso, Go, Make, jq, and supporting host utilities.
Packer is installed from the HashiCorp apt repository. The foreign-architecture
`qemu-user-static` registration is activated and validated before installation
continues on every supported host.

These packages are DANTE-owned when they were absent at the beginning of the
task. Do not preinstall them merely to satisfy this task: the ownership marker
allows `uninstall-nico-vm-prereqs` to remove only what DANTE added and preserve
operator-managed packages.

These packages are DANTE-owned when they were absent at the beginning of the
task. Do not preinstall them merely to satisfy this task: the ownership marker
allows `uninstall-nico-vm-prereqs` to remove only what DANTE added and preserve
operator-managed packages.

Before apt installation, the task records which removable direct
prerequisites are absent. The ownership marker is a sibling of the working
directory (for example, `/home/username1/nico/.vm.dante-installed-packages` for
`/home/username1/nico/vm`), so `destroy-nico-vms` can remove the VM workspace
without losing package ownership. Repeated installs preserve the original
marker.

## Example

Use the DANTE-container-bundled executable:

```yaml
tasks:
  install-nico-vm-prereqs:
    working_directory: /home/username1/nico/vm
    runtime_user_id: 0
```

For development, override it with a controller-local executable:

```yaml
tasks:
  install-nico-vm-prereqs:
    working_directory: /home/username1/nico/vm
    local_vm_binary_path: /absolute/path/to/build/bin/vm
```

## Output

The result records the working directory, exact executable path, source kind
(`dante-bundled-binary` by default),
SHA-256 digest, reported `vm` version, effective runtime UID, user-daemon
installation status, complete `vm doctor` output, and readiness status. The
streamed task log includes the verified user-lingering confirmation.
