<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Vendored vm source

This production-only source snapshot was refreshed from NVIDIA's `vmctl`
`vmctl-1` working tree on 2026-09-14. The exact source contents are identified
by the SHA-256 below; this working-tree refresh does not assert a Git revision.
It replaces the 2026-09-08 snapshot of commit
`939ab3edae2dd8c860857c569c3ee7bdbfe738bb`.

DANTE rehomes the Go module path under `github.com/nvidia/dante/src/vm`,
builds `cmd/vm` for Linux/amd64 and Linux/arm64, and stores the matching
controller payloads under `/dante/src/nico-vm-tools` in the runtime container.

The refresh includes the versioned BMC `boot_selection` and `set_boot_media`
operations required by the DPF installer, the matching `vm-bmc-virsh` adapter,
and state migration 35 for reserving and consuming one-time media boots.
Existing schema-34 state is upgraded by the VM runtime when opened.

The import includes `go.mod`, `go.sum`, production Go packages under `cmd/`
and `internal/`, embedded state migrations, and the bounded
`library/bmc/shims/virsh` adapter used by NICo's `bmc-mock`. Tests, testdata,
examples outside that production shim, other documentation, Git metadata,
generated binaries, VM images, caches, and runtime state are excluded.
DANTE retains the imported Apache-2.0 SPDX headers.

Before this provenance file and the DANTE module-path adaptation were added,
the SHA-256 of the sorted manifest of the 340 imported files was
`b8298362644a0aaaaefbfd024e4ca27b944e0ff2e07e951a3e9eed22bd74e0b1`. Each manifest line contains the file's SHA-256, two spaces, its
source-relative POSIX path, and a newline; lines are sorted by path.

## DANTE divergences from the snapshot

These changes are not in the `vmctl` snapshot and must be carried forward
(or upstreamed) on the next refresh:

- Stack manifests accept `machine_type` on a VM (`internal/stack/config.go`,
  `stackdiff: recreate`), plumbed through `machinespec.Overrides.MachineType`
  into `domain.Machine.MachineType`, which the QEMU client already honored as
  the full `-machine` value (it appends `accel=` unless present). DANTE uses
  `virt,virtualization=on` on ARM64 managed hosts so nested KVM guests get a
  virtual EL2. The resolver rejects values containing whitespace.
- `internal/clients/qemu/command.go` resolves the system emulator through
  `VM_QEMU_SYSTEM_AARCH64` / `VM_QEMU_SYSTEM_X86_64` from the daemon's own
  environment before falling back to the PATH name, so a host can run guests
  on a newer QEMU build (nested virtualization needs 10.1.0+) while the distro
  package stays installed. DANTE sets the variable through a
  `vm-daemon.service` user drop-in written by `install-vmaas-host-qemu`.
- Unit tests for the above live in `internal/clients/qemu/command_test.go`,
  `internal/machinespec/resolver_test.go`, and
  `internal/stack/config_machine_type_test.go`.
- `internal/vmd/power.go`: a BMC `GracefulShutdown` (`vm stop`) that the
  guest ignores is escalated to `vm kill` when the guest is still running
  afterwards. A guest parked in UEFI firmware never answers ACPI power-down,
  and NICo's host power cycle retries GracefulShutdown forever otherwise
  (seen live after recreating hosts). Test: `internal/vmd/power_shutdown_test.go`.
