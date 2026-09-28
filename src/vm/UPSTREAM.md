<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Vendored vm source

Refreshed on 2026-09-28 from committed vmctl `main`, revision
`9a26876710886a38053fa9934aed830f0f21b510` (native QEMU 10.2.4).
`source-manifest.sha256` records the unmodified source inputs; its SHA-256 is
`559a9480ce41ef11dde67d8d8d2f989e2efb4edec8563b1d5e50600b478054f6`.

DANTE rehomes `github.com/nvidia-dev/vmctl` to
`github.com/nvidia/dante/src/vm`. The snapshot includes production Go code,
embedded state migrations and native QEMU build inputs, the public device SDK,
the mlx5 model, and the BMC virsh adapter. General upstream test suites, examples,
generated binaries, VM images, caches, runtime state, and Git metadata are
excluded. DANTE-specific regression tests are retained and adapted to the new
APIs. Selected mlx5 HCA-policy tests cover DOCA Ethernet initialization, including
signature-error drain policy and empty special-context queries without RDMA keys.

This refresh upgrades managed native QEMU to 10.2.4 and includes upstream
PCI-placement and durable power-operation updates. Install it with its matching daemon and native QEMU
support. Existing runtime state must be backed up before upgrading a host.

## DANTE adaptations

- VM `machine_type` remains a stack field that requires recreation. It flows
  through canonical machine resolution and supports `virt,virtualization=on`
  for nested ARM KVM. Values containing whitespace are rejected.
- `VM_QEMU_SYSTEM_AARCH64` and `VM_QEMU_SYSTEM_X86_64` continue to select the
  emulator from the daemon environment. An absolute override also takes precedence
  for native-device launches; that binary must implement the native frontend.
  Bare executable names use the managed native QEMU when installed, otherwise
  the daemon PATH. An invalid absolute override fails instead of silently
  selecting another build.
- BMC graceful shutdown retains DANTE's forced-stop fallback when shutdown
  fails and inspection confirms that the guest is still running. The adapter
  now lives in `internal/app/power.go`; canceled operations do not escalate.

## Embedded DPF reference

The embedded `nico_dpf/assets/reference` snapshot refreshes `internal`, `pkg`,
`devices/mlx5`, and `examples/nico-local-dpf` from the same commit, run through
`src/dante/scripts/import_nico_dpf.py`. Its `manifest.json` records every
imported file digest. This refresh imports upstream main's current
`examples/nico-local-dpf` tree as-is, including its device topology and test
layout; it no longer preserves a DANTE-specific topology distinct from
upstream's. See "2026-09-28 device build and SDK refresh" below for the
resulting DANTE-side test breakage this surfaced.

## 2026-09-28 device build and SDK refresh

Pulled upstream commits `09a0f1a4..9a268767` (7 commits) on top of the
2026-09-23 base pin:

- `09a0f1a4` fix: implement mlx5 firmware telemetry counters.
- `391666b8` fix(mlx5): implement Q counters (ALLOC/DEALLOC/QUERY_Q_COUNTER)
  and ACCESS_REG PPCNT/NODE_DESC, needed for a stock (non-blacklisted
  mlx5_ib) Linux 7.0 kernel guest to complete switchdev-mode representor
  probe without the kernel BUG() upstream's HANDOFF.md describes. PPCNT
  returns always-zero counters for the three unconditionally-advertised
  groups; QUERY_VPORT_COUNTER (a separate opcode) is still unimplemented and
  switchdev enablement does not fully succeed on that kernel.
- `b9e9b09e` fix(mlx5): the receive path no longer silently drops frames on
  a full queue; forwardSwitch's external-uplink, host-functions, and
  SF/VF-representor destinations now always report frames consumed and count
  drops (QueueFullDrops/QueueFullRejections) instead of holding them
  indefinitely, which upstream's real-hardware testing found could stall a
  receiver for tens of seconds and collapse TCP's congestion window. Adds
  per-flow switch queues (5-tuple, or Ethernet src/dst/ethertype for non-IP
  traffic) so one stalled flow cannot head-of-line-block unrelated flows.
  Also includes hot-path performance work (precomputed wire-field lookups,
  byte-aligned field access, skipping zero-masked flow-table words, caching
  peer lists) with no behavior change.
- `2f669e08` feat(mlx5): representor miss metering and vendor DPU driver
  (folded into the 2026-09-24 mlx5 device refresh below; re-synced here for
  consistency with the other commits in this range).
- `31c55e4c` feat(devices): `vm devices build` compiles a device's Go main
  package into the local device package cache against a device-only SDK
  embedded in the vm binary (`devicesdk.go`, `pkg/device/descriptor.go`),
  with no vmctl checkout, download, or checked-in `device.json`. Stack
  `build:` declarations use the same builder. `ModulePath` for the embedded
  SDK is rewritten to `github.com/nvidia/dante/src/vm` so device modules
  compile against DANTE's import paths, not upstream's.
- `fc675a88` feat(host): `vm host setup --apply --device-builds` installs a
  checksum-verified, managed Go toolchain (`internal/gotoolchain`, pinned to
  go1.26.7) and a C compiler for native device builds; `vm doctor` reports
  `go`/`cc` availability and the expected managed Go version. Also fixes
  MANAGE_PAGES so drivers that give an empty boot-page set (e.g. the DPU
  image's MLNX_OFED driver) can probe; MANAGE_PAGES's input length check
  changed from fixed 16 bytes to a variable length in units of pages, which
  dante's prior ad-hoc mlx5 refresh had NOT applied (see below).
- `9a268767` Replace DPU OS cli shims with official binaries under a new
  device mock (no vendored-path changes beyond what the commits above cover).

The 2026-09-24 ad-hoc mlx5 device refresh (below) was done from a stale local
vmctl checkout and included one line of drift not present in any upstream
commit: `commands.go`'s short-input gate incorrectly listed `opManagePages`
alongside the fixed-16-byte opcodes, which broke MANAGE_PAGES's new
variable-length page-give path (test failure caught by `go test` and fixed
here by removing it). Several mlx5 `_test.go` files carried over by that same
refresh (`counters_test.go`, `meter_test.go`, `pages_test.go`) were similarly
stale against the new `receive()`/MANAGE_PAGES behavior and have been
re-synced verbatim from upstream.

New vendored packages in this refresh: `internal/devicepackage/build.go`,
`internal/gotoolchain/`, `internal/clients/godownload/`,
`internal/deviceartifact/local.go`, `pkg/device/descriptor.go`, and
`devicesdk.go` (module root). `devices/mlx5/go.mod`/`go.sum` (a standalone
module upstream uses only for its own checkout builds/tests, per its own
comment: "vm builds use its embedded SDK") were deliberately NOT vendored;
`devices/mlx5` stays part of the single `src/vm` module, matching how it was
already integrated. `internal/devicepackage/*_test.go`,
`internal/gotoolchain/toolchain_test.go`,
`internal/clients/godownload/download_test.go`,
`internal/clients/godevice/build_test.go`, `internal/device/build_test.go`,
`internal/host/device_build_setup_test.go`, and their testdata were excluded
as general upstream test suites/tooling, consistent with existing policy.

Caveat: refreshing the embedded DPF reference's `examples/nico-local-dpf`
tree to upstream main (see "Embedded DPF reference" above) broke
`src/dante/pkg/dsx/nico_dpf`'s `TestHostAdapterAgainstSnapshot`
(`adapter_test.py`): device naming (`nic-N` vs `mlx5nic-N`), HBN-owner call
counts, and sysfs-mount error wording all diverge from what that DANTE test
suite expects. This is DANTE product-adapter behavior, not a vendoring
mechanics issue, and was left for a human decision rather than guessed at.

## mlx5 device refresh, 2026-09-24

Refreshed `devices/mlx5` from the local `~/Projects/vm` working tree without
querying Git or claiming a commit revision. The base vmctl runtime and DANTE
adaptations above remain in place. Imported the device's production Go files
and model regression tests, preserving DANTE's module-path rewrite. The embedded
DPF reference contains the same complete device source tree; its existing
example/library topology is preserved.

The update implements representor miss metering through flow-meter ASO,
including meter lifecycle and packet enforcement, and bulk flow counters needed
by the vendor driver's counter-pool cleanup. Upstream isolated ARM vendor-driver
acceptance passed unlimited/limited/restored traffic, counter clearing, refill,
and restart checks. This does not establish VMaaS VPC forwarding. Existing DPUs
need a compatible vendor runtime driver to expose `rep_config/miss_rl_cfg`;
updating the emulated device does not replace their installed drivers.

No vendor kernel driver source is included in this refresh. Per-file upstream
input hashes are recorded in `source-manifest.sha256`; the embedded reference
has its own complete `manifest.json`.
