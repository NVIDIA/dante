<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Embedded NICo VM source inputs

These source-only assets were derived from the `examples/nico-local` and
`examples/nico-e2e/images/{dpu-agent,dhcp-server}` trees in the sibling `vm`
development repository on 2026-08-21. Generated qcow images, Packer manifests,
caches, runtime state, and example prose are intentionally excluded.

The SHA-256 of the sorted `sha256sum` manifest for the included upstream files
was `a888a9fbac21ed18547f89213c71e2889fd2c360e2adec14f0017bc980a70ca7`.
DANTE then adapted the orchestration scripts for streamed sudo credentials,
mandatory forced reconciliation, MicroK8s-owned Multus readiness, exact NICo
state snapshot and restoration, best-effort partial-state cleanup, and building the
embedded TFTP helper without depending on the sibling `vm` Go module. Default
source-derived binaries and registry images are rebuilt instead of trusting
fixed-name outputs left by an earlier deploy.

The manifest digest above identifies the exact imported source snapshot before
the DANTE adaptations. The adapted copies in this directory are DANTE source
files licensed under Apache-2.0, as declared by their SPDX headers and the
repository's root `LICENSE` file.

On 2026-10-01 the DPF and non-DPF BMC paths were unified here. Both use
`nico-local/bmc`, `nico-local/build-bmc-mock.sh`, and one simulator patch,
`nico-local/bmc-mock/vmctl-bmc-runtime.patch`. The default source is
infra-controller commit `921fe91f7826bb0947e47c9fda74578c26639e32`, recorded
in `nico-local/bmc-mock/source.env`. Config may override the source directory,
repository, or full commit. Builds use isolated copies and exact patch
applicability; the original checkout is never patched.

On 2026-10-08 the shared patch also adopted vmctl PR #244's persistent
AccountService implementation, ported to this newer simulator's grouped CLI
and generic callback APIs. Both generated BMC backends load the guest-owned
account file before serving requests. The raw upstream patch remains in the
reference manifest; the combined runtime patch is the build/cache identity.
The launcher mounts `/var/lib/vm-bmc-mock` read-write and selects `accounts.json`.

The unified patch combines successful-reset event logs and one-shot boot
handling with DPF's media identity and explicit media boot actions. Periodic
power observation, unknown-state handling, configurable firmware inventory,
and persistent Redfish boot selection are already in the pinned upstream.
The former separate firmware/boot-order/event-log patches and DPF simulator
copy have been removed. Both x86_64 and aarch64 guest images use the native
`vm-bmc-virsh` adapter and daemon power protocol.

On 2026-11-06 the BMC moved from a patched bmc-mock to the `vm-bmc-mock`
adapter. Upstream infra-controller now carries the event-log, durable-account,
standalone `ResetToDefaults` and HPE factory-password behavior that
`vmctl-bmc-runtime.patch` added, plus four library seams (router extension,
virtual-media drive lock, exclusive libvirt session and the
`restart_loads_persistent_definition` flag). `nico-local/bmc-mock/adapter`
serves the VM's media identity and `VM.BootOnce` on those seams and is built as
`crates/vm-bmc-mock` of the pinned source with `nico-local/bmc-mock/Containerfile`.
The adapter, its lock update and the Containerfile were
imported from NVIDIA's vmctl-library `584fbdde7454a907425876c4ab349c5c4fddff4d`
(`library/bmc/adapter` and `library/bmc/bmc-mock/Containerfile`). They match
that revision except for one Containerfile comment, which names
`build-bmc-mock.sh` instead of `assemble.sh`, and `adapter/testdata/vm-bmc-virsh`,
which accepts only the argument forms that DANTE's `vm-bmc-virsh` shim accepts
and renders the bmc-mock drives.
Compare the copies with that revision when the adapter is refreshed. The copies keep their upstream copyright and MIT
license notices, and `THIRD_PARTY_NOTICE` lists them; the image license label
is `MIT AND Apache-2.0`, as upstream. `vmctl-bmc-runtime.patch` was removed, and the default
source moved to commit `25655bd505236315190b5019dae3f826048e2042`. `hpe-warm-reset.patch`
was replaced by the adapter's opt-in `--hpe-ilo5-legacy-graceful-restart`,
which `nico-local/bmc/run-bmc.sh` enables only when
`BMC_HPE_ILO5_LEGACY_GRACEFUL_RESTART=true`.

On 2026-11-17 `nico-local/bmc/run-bmc.sh` started running every BMC as a
standalone BMC: the adapter's `--redfish-auth` with the durable factory
accounts, and a persistent per-BMC self-signed certificate (`--cert-path`)
named by `BMC_TLS_SERVER_NAME`. The `BMC_REDFISH_AUTH` and
`BMC_TLS_CERTIFICATE` settings were removed, so no BMC serves unauthenticated
Redfish or the certificate built into the image. NICo already authenticates
with the factory credentials it is given and accepts self-signed BMC
certificates.

The adapter can serve a host BMC's AC power cycle (HPE iLO `AuxCycle`) with
`--tray-power-settle-seconds`, which `nico-local/bmc/run-bmc.sh` passes only
when `BMC_TRAY_POWER_SETTLE_SECONDS` is set. The BMC then keeps the host off
for that time, powers it on again the way a Redfish `On` does, and answers
the cycle; its event log records the power-on. If the host does not start,
the cycle is still answered and the host stays off. Its shim reaches only the
host, so it relies on something else to power the tray's DPUs off meanwhile
and cannot check that. Without the setting the BMC rejects the cycle. For this the default source moved on 2026-12-05 to commit
`018bb3322d3c9cb58622e1cf01f0515e149f506e`, the first that serves the HPE
actions and has `LibvirtCallbacks::with_tray_power_cycle`. That source builds
with Rust 1.100.0, so the Containerfile's toolchain image moved to the digest
its bmc-mock Dockerfile uses, and `Cargo.lock.patch` was regenerated for its
`Cargo.lock`.

The default source moved again on 2026-12-16 to commit
`a2cad48adaea511f408e35746216bd52164038f8` (infra-controller #10317). It adds
the `supermicro_x13` host profile that csc-host's BMC runs, reports the boot
override as `Disabled` when none is set, boots `UsbCd`, and answers a virtual
media insert once the image is queued, fetching it again when the host resets.
Those virtual media changes apply to every host profile. The toolchain image
is unchanged, and `Cargo.lock.patch` was regenerated for its `Cargo.lock`.

The adapter can also serve that cycle, and a Redfish `FullPowerCycle`, with
a board power attachment: `--board-power`, which `nico-local/bmc/run-bmc.sh`
passes when the host BMC's machine has vmctl-library's board power controller
(PCI `1234:11f2`). The launcher gives the container the device's one register,
and the BMC then powers the host, its DPU and the DPU's BMC off and on again
through the shim's `board-full-power-cycle`, joins a repeated request to the
cycle that is running or ended within its retry window, records the reset in
the event log, and makes sure the DPU and its BMC are on before it starts or
restarts the host. The settle time and the attachment exclude each other.
The BMC watches a cycle for up to five minutes: a request waits three, and
a cycle that ends later is still accounted for and answers a repeated
request within the retry window. While the BMC watches a cycle, a PATCH of
the system's boot settings waits or gets HTTP 409.
This is from vmctl-library main at
`b81401441b9a9144eaf75387e4894d5db29d0bf3` (#91), imported on 2026-12-10:
`library/bmc/adapter/src/redfish.rs`, `src/tests/board.rs` and
`testdata/vm-bmc-virsh`, the adapter's option, the launcher's register mount,
and `library/bmc/bmc-mock/stage-board-session.py` with `board-session.rs`.
The last two add the board cycle request to the pinned bmc-mock's libvirt
actor when `build-bmc-mock.sh` assembles the workspace; the script matched the
actor of the pinned source unchanged, and fails on one it does not recognize.
The copies match that revision except for these DANTE differences. The
adapter keeps iLO's precondition: an `AuxCycle` for a host that is not off
goes on to bmc-mock's own handler, which refuses it, where the library's
adapter cycles the board in any power state. A request that joins a cycle,
or arrives while the BMC still watches one, is not refused. A host power
request the BMC accepts that is not a cycle ends a cycle's retries: where the
library's adapter answers a cycle request within the retry window with the
result of the cycle that ended, also after a forced power-off in between,
DANTE's `src/redfish.rs` runs a new cycle, under iLO's precondition again. A
power request accepted while a cycle runs does not disturb it, and that cycle
has no retries once it has ended, because the backend carries the request out
after it. The backend's own memory of a cycle that ended after its request
timed out (`late_board_completion` in `board-session.rs`) is unchanged: for
its retry window it still answers the next cycle request, so after a host
power request the adapter fails that cycle request with HTTP 500 instead of
passing the old result on, and a real cycle runs once the window is over.
The backend would have to drop that result when it carries out a host power
request for the cycle to run at once. `src/tests/board.rs`
therefore forces the host off in its HPE test and has DANTE's tests of the
refusal, of the sequence, of a failed cycle and of these power requests.
`src/main.rs` keeps the tray
settle time and rejects the option for a DPU BMC or together with the settle
time. One tray test sets the host's power itself, because the stand-in shim
now tracks it. The BMC image's shim is vmctl's copy, not the library's: until
vmctl's shim reports a host that booted with a failed auxiliary rail (exit
status 7) and keeps waiting for a cycle the BMC tracks, such a cycle reads as
failed and a cycle longer than three minutes ends with the shim's deadline.

On 2026-12-10 the adapter gained `--chassis-serial`, which vmctl-library's
copy does not have. It replaces the serial bmc-mock derives from the BMC's MAC
address with the configured one, which Redfish reports as the host's system and
chassis `SerialNumber`; the host's DPUs keep their serials. Only a host-role BMC
with the `hpe_proliant_dl380a_gen11` or `supermicro_x13` profile accepts
it, the profiles whose system and chassis both report that serial; other
profiles and DPU BMCs, whose
serial must match their host's inventory, refuse it at startup.
`nico-local/bmc/run-bmc.sh` passes it only when `BMC_CHASSIS_SERIAL` is set,
so a BMC without the setting reports the serial it did before.

On 2026-12-17 the adapter gained `--gpu-count`, `--gpu-model`,
`--gpu-manufacturer` and `--gpu-absent-file` (`adapter/src/gpu.rs`), which
vmctl-library's copy does not have. A host BMC then lists simulated GPUs the
way a server BMC lists installed ones, as Redfish processors of its system:
the system gains a `Processors` link, the collection lists `GPU_0` onward, and
each member is a `Processor` with `ProcessorType` `GPU`, the configured
`Manufacturer` (`NVIDIA` by default) and `Model`, and `Status` `Enabled`/`OK`.
Only a host-role BMC with the `hpe_proliant_dl380a_gen11` or `supermicro_x13`
profile accepts them, the profiles that have no processor inventory of their
own; other profiles and DPU BMCs refuse them at startup. It is an inventory
only: the host gets no device, and the BMC serves no metrics or sensors for
the GPUs. Every reader that follows the new link sees the GPUs, also the
absent ones, not only a reader that counts them: NICo's hardware health
discovery reads each processor, and its BMC explorer records the processors of
the systems it reads them from (in NICo v2.4.0, one NVIDIA platform and not
these profiles).

The absent file names the GPUs whose slots are empty. The BMC keeps such a
GPU in the collection and reports its `Status` `State` as `Absent`, until the
id is removed from the file. Its format:

- UTF-8 text of processor ids separated by whitespace (spaces, tabs, line
  ends, also CRLF), optionally after a byte order mark.
- An id is exactly what the BMC lists: `GPU_0`, `GPU_12`. `gpu_0`, `GPU_01`
  and `GPU_0,GPU_1` are not ids. An entry that is not the id of a listed GPU
  is ignored and logged (the first eight of a file); the other entries count.
- A missing file names no GPU.
- A file the BMC cannot use changes nothing: the BMC keeps the list it read
  last, which is empty if it never read one, and logs why. That is a file
  larger than 64 KiB, one that is not UTF-8 or cannot be read, and anything
  that is not a regular file. A symbolic link is followed and must lead to a
  regular file.
- The BMC checks the file's identity, size and times for every processor
  request and reads it only when they changed, so reading the collection with
  all its members reads it at most once, and a change is logged once.
- Replace the file by writing a new one beside it and renaming it over the
  old one. A shell redirect empties the file before it writes, and a request
  in between would report every GPU present.

Redfish cannot change the file.
`nico-local/bmc/run-bmc.sh` passes the options only when `BMC_GPU_COUNT` is
1 to 255, with the required `BMC_GPU_MODEL` and the optional
`BMC_GPU_MANUFACTURER` (letters, digits, `.`, `_` and `-`, with spaces
between them, such as `NVIDIA GB200`; vmctl writes every value of
`/etc/vm/environment` in single quotes and the launcher passes them on
quoted), and names
`/var/lib/vm-bmc-mock/gpu-absent` on the BMC's machine as the absent file.
For example, in a stack's host BMC:

```yaml
env:
  BMC_GPU_COUNT: {value: "2"}
  BMC_GPU_MODEL: {value: "NVIDIA GB200"}
```

and, on that BMC's machine,

```sh
echo GPU_1 >/var/lib/vm-bmc-mock/gpu-absent.new
mv /var/lib/vm-bmc-mock/gpu-absent.new /var/lib/vm-bmc-mock/gpu-absent
```

reports the second GPU as absent and `rm /var/lib/vm-bmc-mock/gpu-absent`
as present again. A BMC without the count answers as before: its system has
no `Processors` link and the collection answers 404. No stack sets it.

## NICo DPF inputs

DANTE maintains the NICo scenario in `reference/examples/nico-local-dpf`,
based on the Apache-2.0 vmctl core profile from
`c2fc9c4b8f82b8eba4d5d2fc2d042a2c92e82a8c`. It uses the stack and DPU
configuration in `../../nico_dpf/assets`. The deployment phases, service
verification and BFB publication are maintained in this repository. The
Redfish proxy and installer configuration are shared with the DSX simulator
under `../../dsx_os_sim/assets/site`. The controller CLI and shim pins are
maintained separately in `assets/ci/vmctl-artifacts/fetch-release.sh`.

The DSX blueprint's `source_inputs` selects device, SDK, and recipe inputs
from checksum-pinned vmctl core and library archives. Local inputs take
precedence, then archives in declaration order. Upstream example trees are
excluded. Go source is stored as data with a `.txt` suffix until staging.
Assembly generates `manifest.json` in the disposable build tree. Both the
deployment archive and publication build validate its file digests.

To update dependencies, change the relevant commit and archive digest together
in `blueprint.yaml`. Run `just build-blueprint dsx` and `just test-blueprint dsx`
from `orchestration/`, then verify the new media in a fresh NICo deployment.
