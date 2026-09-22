<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Vendored vm source

Refreshed on 2026-09-22 from the local `vm-mlx5-standalone` working tree.
No Git revision is asserted. `source-manifest.sha256` records the unmodified
source inputs; its SHA-256 is
`359ba4bdd771058575538f448ff639fd78d03b2153439c092c35e7ca4c2070a3`.

DANTE rehomes `github.com/nvidia-dev/vmctl` to
`github.com/nvidia/dante/src/vm`. The snapshot includes production Go code,
embedded state migrations and native QEMU build inputs, the public device SDK,
the mlx5 model, and the BMC virsh adapter. Upstream tests, examples, generated
binaries, VM images, caches, runtime state, and Git metadata are excluded.
DANTE-specific regression tests are retained and adapted to the new APIs.

This refresh adds format 0.5 stacks, native device attachments, and the mlx5
software device framework. Install it with its matching daemon and native QEMU
support. Existing runtime state must be backed up before upgrading a host.

## DANTE adaptations

- VM `machine_type` remains a stack field that requires recreation. It flows
  through canonical machine resolution and supports `virt,virtualization=on`
  for nested ARM KVM. Values containing whitespace are rejected.
- `VM_QEMU_SYSTEM_AARCH64` and `VM_QEMU_SYSTEM_X86_64` continue to select the
  emulator from the daemon environment. Native-device launches additionally
  use the managed native-QEMU resolver, selecting the emulator basename even
  when the non-device override is an absolute path.
- BMC graceful shutdown retains DANTE's forced-stop fallback when shutdown
  fails and inspection confirms that the guest is still running. The adapter
  now lives in `internal/app/power.go`; canceled operations do not escalate.
